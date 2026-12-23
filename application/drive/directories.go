// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package drive

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/xslices"
	"go.wdy.de/nago/pkg/xtime"
)

// directories enters files and folders into their parent directory. Reading, sorting and writing a directory gets
// expensive with its size. Therefore, everything, which has to wait for the lock, is entered at once with whatever else
// waits for the same directory.
type directories struct {
	mutex *sync.Mutex // of all use cases, which change the tree
	bus   events.Bus
	repo  Repository
	rdb   *rebac.DB

	waitingMutex sync.Mutex
	waiting      map[FID][]*entry
}

// entry is a file or folder, which has to be entered into a directory.
type entry struct {
	subject auth.Subject
	name    string

	// apply checks the permissions and returns the new state of the file, based on what has the same name, if anything.
	// If nothing has to be saved, changed is false.
	apply func(parent File, existing option.Opt[File]) (file File, changed bool, err error)

	// the result, valid after done
	file File
	err  error
	done chan struct{}

	// orphan tells, that the file is saved, but not its directory, so that nobody can find it.
	orphan bool
}

func newDirectories(mutex *sync.Mutex, bus events.Bus, repo Repository, rdb *rebac.DB) *directories {
	return &directories{mutex: mutex, bus: bus, repo: repo, rdb: rdb, waiting: map[FID][]*entry{}}
}

// enter returns, after all entries have got their result.
func (d *directories) enter(parent FID, entries ...*entry) {
	if len(entries) == 0 {
		return
	}

	for _, e := range entries {
		e.done = make(chan struct{})
	}

	d.waitingMutex.Lock()
	first := len(d.waiting[parent]) == 0
	d.waiting[parent] = append(d.waiting[parent], entries...)
	d.waitingMutex.Unlock()

	if first {
		// all others, who arrive until we get the lock, rely on us
		d.enterWaiting(parent)
	}

	for _, e := range entries {
		<-e.done
	}
}

var errNotEntered = errors.New("the directory has not been updated")

func (d *directories) enterWaiting(parent FID) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	d.waitingMutex.Lock()
	entries := d.waiting[parent]
	delete(d.waiting, parent)
	d.waitingMutex.Unlock()

	// also after a panic
	defer func() {
		for _, e := range entries {
			if e.err == nil && (e.orphan || e.file.ID == "") {
				e.err = errNotEntered
			}

			if e.orphan {
				d.deleteOrphan(e.file.ID)
			}

			close(e.done)
		}
	}()

	if err := d.enterAll(parent, entries); err != nil {
		for _, e := range entries {
			e.err = err
		}
	}
}

func (d *directories) deleteOrphan(fid FID) {
	defer func() {
		// the others still wait for their result
		if r := recover(); r != nil {
			slog.Error("panic while deleting a file without a directory", "file", fid, "panic", r)
		}
	}()

	if err := d.repo.DeleteByID(fid); err != nil {
		slog.Error("cannot delete a file without a directory", "file", fid, "err", err)
	}
}

// load returns the directory with the given id.
func (d *directories) load(fid FID) (File, error) {
	optFile, err := readFileStat(d.repo, fid)
	if err != nil {
		return File{}, fmt.Errorf("cannot open parent file: %w", err)
	}

	if optFile.IsNone() {
		return File{}, fmt.Errorf("parent file does not exist: %s: %w", fid, os.ErrNotExist)
	}

	file := optFile.Unwrap()
	if !file.IsDir() {
		return File{}, fmt.Errorf("parent file is not a directory: %s: %w", fid, os.ErrInvalid)
	}

	return file, nil
}

// enterAll requires the lock.
func (d *directories) enterAll(parent FID, entries []*entry) error {
	dir, err := d.load(parent)
	if err != nil {
		return err
	}

	files, err := loadEntries(d.repo, dir.Entries.All())
	if err != nil {
		return err
	}

	byName := filesByName(files)
	var changes []Activity
	created := map[FID]bool{}
	var log []LogEntry
	for _, e := range entries {
		existing := option.None[File]()
		if file, ok := byName[e.name]; ok {
			existing = option.Some(file)
		}

		file, changed, err := e.apply(dir, existing)
		if err != nil {
			e.err = err
			continue
		}

		if changed {
			if err := d.repo.Save(file); err != nil {
				e.err = fmt.Errorf("cannot save file: %w", err)
				continue
			}

			changes = appendLast(changes, file)
		}

		file.repo = d.repo
		e.file = file
		byName[e.name] = file
		if existing.IsNone() {
			files = append(files, file)
			created[file.ID] = true
			log = append(log, LogEntry{Added: option.Pointer(&Added{FID: file.ID, ByUser: e.subject.ID(), Time: xtime.Now()})})
		}

		// it may also be the second version of a new file
		e.orphan = created[file.ID]
	}

	if len(created) > 0 {
		dir.AuditLog = dir.AuditLog.Append(log...)
		dir.Entries = xslices.Wrap(sortEntries(files)...)
		if err := d.repo.Save(dir); err != nil {
			err = fmt.Errorf("cannot save parent file: %s: %w", dir.ID, err)
			for _, e := range entries {
				if e.err == nil && e.orphan {
					e.err = err
				}
			}

			return nil
		}

		for _, e := range entries {
			e.orphan = false
		}

		for _, added := range log {
			if v, ok := added.Unwrap(); ok {
				changes = append(changes, v)
			}
		}

		// The new files inherit the ReBAC grants (user/group per-file permissions) of the directory, analogous to the
		// owner, group and mode. This is best-effort: the files are already there.
		for fid := range created {
			if err := copyGrantsFromParent(d.rdb, parent, fid); err != nil {
				slog.Error("cannot inherit rebac grants from parent", "parent", parent, "child", fid, "err", err)
			}
		}
	}

	for _, change := range changes {
		d.bus.Publish(change)
	}

	return nil
}

// appendLast appends the latest change of the file.
func appendLast(changes []Activity, file File) []Activity {
	if last, ok := file.AuditLog.Last(); ok {
		if v, ok := last.Unwrap(); ok {
			return append(changes, v)
		}
	}

	return changes
}

// filesByName ignores stale references. As [File.EntryByName], it prefers the first one of equal names.
func filesByName(files []File) map[string]File {
	res := make(map[string]File, len(files))
	for _, file := range files {
		if _, ok := res[file.Filename]; !ok && !file.stale() {
			res[file.Filename] = file
		}
	}

	return res
}

// mkdirs creates those of the named directories, which do not exist yet. The result has the same order as the names.
func (d *directories) mkdirs(subject auth.Subject, parent FID, names []string, opts MkDirOptions) []*entry {
	res := make([]*entry, 0, len(names))
	for _, name := range names {
		res = append(res, &entry{
			subject: subject,
			name:    name,
			apply: func(parentFile File, existing option.Opt[File]) (File, bool, error) {
				return applyMkDir(subject, parentFile, name, existing, opts)
			},
		})
	}

	valid := slices.DeleteFunc(slices.Clone(res), func(e *entry) bool {
		e.err = ValidateName(e.name)
		return e.err != nil
	})
	d.enter(parent, valid...)
	return res
}
