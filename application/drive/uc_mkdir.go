// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package drive

import (
	"fmt"
	"os"
	"sync"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/xslices"
	"go.wdy.de/nago/pkg/xtime"
)

func NewMkDir(mutex *sync.Mutex, bus events.Bus, repo Repository, rdb *rebac.DB) MkDir {
	return newMkDir(newDirectories(mutex, bus, repo, rdb))
}

func newMkDir(dirs *directories) MkDir {
	return func(subject auth.Subject, parent FID, name string, opts MkDirOptions) (File, error) {
		res := dirs.mkdirs(subject, parent, []string{name}, opts)[0]
		if res.err != nil {
			return File{}, res.err
		}

		return res.file, nil
	}
}

// applyMkDir returns the existing directory or a new one, which has to be saved.
func applyMkDir(subject auth.Subject, parent File, name string, existing option.Opt[File], opts MkDirOptions) (file File, changed bool, err error) {
	if !(parent.CanWrite(subject) || subject.HasResourcePermission(rebac.Namespace(parent.repo.Name()), rebac.Instance(parent.ID), PermMkDir)) {
		return File{}, false, fmt.Errorf("cannot create directory, either grant write permission to parent or PermMkDir: %w", user.PermissionDeniedErr)
	}

	if existing.IsSome() {
		file := existing.Unwrap()
		if !file.CanRead(subject) {
			return File{}, false, fmt.Errorf("cannot read child entry file %s: %w", file.ID, user.PermissionDeniedErr)
		}

		if !file.IsDir() {
			return File{}, false, fmt.Errorf("child entry exists and is not a directory %s: %w", file.ID, os.ErrExist)
		}

		return file, false, nil
	}

	file = File{
		ID:       data.RandIdent[FID](),
		Filename: name,
		Owner:    opts.User,
		Group:    opts.Group,
		FileMode: os.ModeDir | opts.Mode.Perm(),
		Parent:   parent.ID,
	}

	if file.Owner == "" {
		// do not inherit owner, this is the given subject
		file.Owner = subject.ID()
	}

	if file.Group == "" {
		// inherit from context
		file.Group = parent.Group
	}

	if opts.Mode == 0 {
		// inherit from context
		file.FileMode = os.ModeDir | parent.FileMode
	}

	file.AuditLog = xslices.Wrap[LogEntry](LogEntry{Created: option.Pointer(&Created{
		Filename: file.Filename,
		Owner:    file.Owner,
		Group:    file.Group,
		FileMode: file.FileMode,
		Parent:   file.Parent,
		ByUser:   subject.ID(),
		Time:     xtime.Now(),
	})})

	return file, true, nil
}
