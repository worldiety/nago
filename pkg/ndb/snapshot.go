// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ndb

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// SnapshotAdd adds a file of a snapshot. name is the path of the file relative to the directory of the snapshot,
// separated by slashes. It reads size bytes from r before it returns.
type SnapshotAdd func(name string, size int64, r io.Reader) error

// Snapshotter is the capability of an [Engine] to copy a consistent image of its files while it is in use, see
// [DB.Snapshot].
type Snapshotter interface {
	Engine

	// Snapshot calls add with the files of a consistent image of the engine instance, named relative to its
	// directory: an engine opened on these files has the state of a crash at one moment during the call. Writers wait
	// at most while that moment is taken.
	Snapshot(ctx context.Context, add SnapshotAdd) error
}

// snapshotDirPrefix starts the names of the directories, in which a [SnapshotImage] holds files. An engine removes a
// directory of that name, which a crash left, when it opens, see [RemoveSnapshotLeftovers].
const snapshotDirPrefix = ".snapshot-"

// SnapshotImage collects the files of a snapshot of an engine instance at its moment and copies them afterwards,
// while the engine goes on. An engine takes the moment under its locks: it holds the files, which may be renamed or
// removed afterwards (Hold), copies the bytes, which may be overwritten in place, into memory (SnapshotBytes), and
// names the ranges, which do not change any more (SnapshotRange). Then it releases its locks and calls Copy.
type SnapshotImage struct {
	dir     string // the directory of the engine instance
	holdDir string // created by the first Hold, which links a file
	held    int
	files   []snapshotFile
	open    []*os.File
}

type snapshotFile struct {
	name  string
	parts []SnapshotPart
}

// SnapshotPart is a part of the content of a file of a [SnapshotImage].
type SnapshotPart struct {
	data []byte
	held *HeldFile
	path string
	off  int64
	n    int64
}

// HeldFile is a file, whose content at the moment of a snapshot stays readable, also when it is renamed or removed
// afterwards, see [SnapshotImage.Hold]. It does not keep content, which is overwritten in place.
type HeldFile struct {
	link string   // a hard link of the file, or
	f    *os.File // an open handle of it
}

// NewSnapshotImage returns an image of the engine instance in dir.
func NewSnapshotImage(dir string) *SnapshotImage {
	return &SnapshotImage{dir: dir}
}

// SnapshotBytes is a part with the given content.
func SnapshotBytes(data []byte) SnapshotPart {
	return SnapshotPart{data: data, n: int64(len(data))}
}

// SnapshotRange is the part of the file at path from off on with n bytes, which must not change until it is copied,
// e.g. of a file, which is only appended to and neither renamed nor removed meanwhile. Copy opens the file.
func SnapshotRange(path string, off, n int64) SnapshotPart {
	return SnapshotPart{path: path, off: off, n: n}
}

// Range is the part of the held file from off on with n bytes, which must not be overwritten in place until it is
// copied.
func (h *HeldFile) Range(off, n int64) SnapshotPart {
	return SnapshotPart{held: h, off: off, n: n}
}

// Size returns the size of the held file.
func (h *HeldFile) Size() (int64, error) {
	if h.f != nil {
		info, err := h.f.Stat()
		if err != nil {
			return 0, err
		}

		return info.Size(), nil
	}

	info, err := os.Stat(h.link)
	if err != nil {
		return 0, err
	}

	return info.Size(), nil
}

// Hold keeps the file at path, so that its content stays readable for Copy, also when it is renamed or removed
// afterwards: as a hard link in a directory of the image within the directory of the engine, or, if that is not
// possible, as an open handle. A missing file fails with an error, for which errors.Is(err, fs.ErrNotExist) holds.
func (img *SnapshotImage) Hold(path string) (*HeldFile, error) {
	if img.holdDir == "" {
		var rnd [8]byte
		if _, err := rand.Read(rnd[:]); err != nil {
			return nil, err
		}

		dir := filepath.Join(img.dir, snapshotDirPrefix+hex.EncodeToString(rnd[:]))
		if err := os.Mkdir(dir, 0700); err != nil {
			return nil, fmt.Errorf("ndb: create snapshot dir: %w", err)
		}

		img.holdDir = dir
	}

	img.held++
	link := filepath.Join(img.holdDir, strconv.Itoa(img.held))
	if err := os.Link(path, link); err == nil {
		return &HeldFile{link: link}, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	img.open = append(img.open, f)
	return &HeldFile{f: f}, nil
}

// Add adds the file of the given name, relative to the directory of the engine and separated by slashes, whose
// content is the concatenation of the parts.
func (img *SnapshotImage) Add(name string, parts ...SnapshotPart) {
	img.files = append(img.files, snapshotFile{name: name, parts: parts})
}

// Copy calls add with every file in the order of Add.
func (img *SnapshotImage) Copy(ctx context.Context, add SnapshotAdd) error {
	for _, f := range img.files {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err := img.copyFile(f, add); err != nil {
			return fmt.Errorf("ndb: snapshot of %s: %w", f.name, err)
		}
	}

	return nil
}

func (img *SnapshotImage) copyFile(file snapshotFile, add SnapshotAdd) error {
	var readers []io.Reader
	var opened []*os.File
	defer func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}()

	var size int64
	for _, p := range file.parts {
		size += p.n
		switch {
		case p.n == 0:
			continue
		case p.held != nil && p.held.f != nil:
			readers = append(readers, io.NewSectionReader(p.held.f, p.off, p.n))
		case p.held != nil || p.path != "":
			path := p.path
			if p.held != nil {
				path = p.held.link
			}

			f, err := os.Open(path)
			if err != nil {
				return err
			}

			opened = append(opened, f)
			readers = append(readers, io.NewSectionReader(f, p.off, p.n))
		default:
			readers = append(readers, bytes.NewReader(p.data))
		}
	}

	r := &countingReader{r: io.MultiReader(readers...)}
	if err := add(file.name, size, r); err != nil {
		return err
	}

	if r.n != size {
		return fmt.Errorf("read %d of %d bytes", r.n, size)
	}

	return nil
}

// countingReader counts the bytes read, so that a file, which ends before its recorded size, fails the snapshot.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// Close releases the held files: it closes the handles and removes the links.
func (img *SnapshotImage) Close() error {
	var errs []error
	for _, f := range img.open {
		errs = append(errs, f.Close())
	}

	img.open = nil
	if img.holdDir != "" {
		errs = append(errs, os.RemoveAll(img.holdDir))
		img.holdDir = ""
	}

	return errors.Join(errs...)
}

// RemoveSnapshotLeftovers removes the directories, which a [SnapshotImage] of the engine instance in dir has left,
// because the process ended during a snapshot. An engine calls it, when it opens, after it has locked dir.
func RemoveSnapshotLeftovers(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return err
	}

	var errs []error
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), snapshotDirPrefix) {
			errs = append(errs, os.RemoveAll(filepath.Join(dir, e.Name())))
		}
	}

	return errors.Join(errs...)
}

// Snapshot calls add with the files of a consistent image of every engine instance of the database, named relative to
// its root: each instance at a moment of its own, see [Snapshotter]. It opens every instance on the disk. An instance,
// whose kind no engine of this process implements, can not be written by it and is copied as it is.
func (db *DB) Snapshot(ctx context.Context, add SnapshotAdd) error {
	for info, err := range db.Engines() {
		if err != nil {
			return err
		}

		if info.Kind == "" {
			// a directory without marker is no instance
			continue
		}

		dir := filepath.Join(db.root, info.Name)
		prefixed := func(name string, size int64, r io.Reader) error {
			return add(info.Name+"/"+name, size, r)
		}

		if _, err := lookupEngine(info.Kind); err != nil {
			if err := copyDir(ctx, dir, prefixed); err != nil {
				return fmt.Errorf("ndb: snapshot of engine %q: %w", info.Name, err)
			}

			continue
		}

		opt, err := db.LookupEngine(info.Name)
		if err != nil {
			return err
		}

		if opt.IsNone() {
			continue
		}

		s, ok := opt.Unwrap().(Snapshotter)
		if !ok {
			return fmt.Errorf("ndb: engine %q of kind %q can not take a snapshot", info.Name, info.Kind)
		}

		marker := []byte(info.Kind)
		if err := add(info.Name+"/"+engineMarker, int64(len(marker)), bytes.NewReader(marker)); err != nil {
			return err
		}

		if err := s.Snapshot(ctx, prefixed); err != nil {
			return fmt.Errorf("ndb: snapshot of engine %q: %w", info.Name, err)
		}
	}

	return nil
}

// copyDir calls add with every regular file below dir as it is, except lock files and held files of a snapshot.
func copyDir(ctx context.Context, dir string, add SnapshotAdd) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		if d.IsDir() {
			if strings.HasPrefix(d.Name(), snapshotDirPrefix) {
				return filepath.SkipDir
			}

			return nil
		}

		if d.Name() == ".lock" || !d.Type().IsRegular() {
			return nil
		}

		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}

		f, err := os.Open(path)
		if err != nil {
			return err
		}

		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}

		return add(filepath.ToSlash(rel), info.Size(), f)
	})
}
