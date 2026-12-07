// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package tdb

import "io"

// BackupFile is a file of a consistent image of a database, see [DB.BackupFiles].
type BackupFile struct {
	// Name is the name of the file in the directory of the database.
	Name string
	// Size is the length of the file in the image.
	Size int64
	// Reader reads the file of the image. It stays valid, until the database is closed.
	Reader *io.SectionReader
}

// BackupFiles returns the files of a consistent image of the database at the moment of the call: the compacted file
// and the log up to its last complete record. A directory with these files opens with the entries of that moment,
// like after a crash at that moment. Writes and compactions go on meanwhile: the files of the image stay open, even
// after a compaction has replaced them, and the log only grows behind the image. Thus, the caller may read them later,
// e.g. after it has released a lock, which orders the call with other changes.
func (db *DB) BackupFiles() ([]BackupFile, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	if err := db.writable(); err != nil {
		return nil, err
	}

	st := db.st
	snapSize := st.snap.size.Load()
	logSize := st.log.size.Load()
	return []BackupFile{
		{Name: snapName, Size: snapSize, Reader: io.NewSectionReader(st.snap.f, 0, snapSize)},
		{Name: logName, Size: logSize, Reader: io.NewSectionReader(st.log.f, 0, logSize)},
	}, nil
}

// Backup calls add with the files of a consistent image of the database at the moment of the call, see
// [DB.BackupFiles]. add must read r before it returns.
func (db *DB) Backup(add func(name string, size int64, r io.Reader) error) error {
	files, err := db.BackupFiles()
	if err != nil {
		return err
	}

	for _, f := range files {
		if err := add(f.Name, f.Size, f.Reader); err != nil {
			return err
		}
	}

	return nil
}
