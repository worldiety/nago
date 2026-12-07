// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package fs

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// idxDir is the directory of the index within the base directory.
const idxDir = "_idx"

// Backup calls add with the files of a consistent image of the store, with their paths relative to its base
// directory, separated by slashes: first the files of the index at the moment of the call, then every data file. It
// does not block writers and readers. While it runs, a deletion keeps the data file, so that every file, which the
// image refers to, exists; afterwards, the data files, which are not referred to anymore, are removed. A data file,
// which has been written after the moment of the image, may be copied as well. add must read r before it returns.
func (b *BlobStore) Backup(ctx context.Context, add func(name string, size int64, r io.Reader) error) error {
	b.dirLock.Lock()
	files, err := b.db.BackupFiles()
	if err == nil {
		b.backups++
	}
	b.dirLock.Unlock()

	if err != nil {
		return err
	}

	defer b.endBackup()

	for _, f := range files {
		if err := add(path.Join(idxDir, f.Name), f.Size, f.Reader); err != nil {
			return err
		}
	}

	return filepath.WalkDir(b.baseDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		rel, err := filepath.Rel(b.baseDir, p)
		if err != nil {
			return err
		}

		rel = filepath.ToSlash(rel)
		switch {
		case rel == ".":
			return nil
		case rel == idxDir:
			return filepath.SkipDir
		case d.IsDir():
			return nil
		case strings.HasSuffix(rel, ".tmp") || !d.Type().IsRegular():
			// a file, which is being written, see NewWriter
			return nil
		}

		f, err := os.Open(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// written and removed after the moment of the image
				return nil
			}

			return err
		}

		defer f.Close()

		info, err := f.Stat()
		if err != nil {
			return err
		}

		return add(rel, info.Size(), f)
	})
}

// endBackup ends a backup and removes the data files, whose deletion the last running backup has deferred, unless a
// writer has referred to them again meanwhile.
func (b *BlobStore) endBackup() {
	b.dirLock.Lock()
	defer b.dirLock.Unlock()

	b.backups--
	if b.backups > 0 {
		return
	}

	for _, hash := range b.deferredDeletes {
		if b.db.Exists(b.bucketNameRC, hash) {
			continue
		}

		if err := os.Remove(b.filepath(hash)); err != nil && !os.IsNotExist(err) {
			slog.Error("cannot remove a data file, whose deletion a backup has deferred", "file", b.filepath(hash), "err", err)
		}
	}

	b.deferredDeletes = nil
}
