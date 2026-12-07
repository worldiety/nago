// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package tsdb

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.wdy.de/nago/pkg/ndb"
)

var _ ndb.Snapshotter = (*engine)(nil)

// Snapshot implements [ndb.Snapshotter].
func (e *engine) Snapshot(ctx context.Context, add ndb.SnapshotAdd) error {
	return e.db.Snapshot(ctx, add)
}

// Snapshot calls add with the files of a consistent image of the instance, named relative to its directory: every
// point and correction, which a write has returned before the moment of the snapshot, of all columns at the same
// moment, also the points, which only the memory holds, as if a Column.Sync had run before a crash at that moment.
// Writers, compactions and drops wait only while that moment is taken; afterwards they go on, and the image holds the
// files, which they replace or remove (see [ndb.SnapshotImage.Hold]). The moment opens every column on the disk.
func (db *DB) Snapshot(ctx context.Context, add ndb.SnapshotAdd) error {
	// a column, which is not open, would be opened by a writer after the moment, which may repair its open chunk
	names, err := db.SeriesColumns()
	if err != nil {
		return err
	}

	for _, name := range names {
		bucket, column, _ := strings.Cut(name, "/")
		if _, _, err := db.LookupColumn(bucket, column); err != nil {
			return err
		}
	}

	img := ndb.NewSnapshotImage(db.dir)
	defer img.Close()

	if err := db.cut(img); err != nil {
		return err
	}

	return img.Copy(ctx, add)
}

// cut takes the moment of a snapshot: it holds every open column with its head and dictionary, so that nothing
// changes meanwhile, and records their files.
func (db *DB) cut(img *ndb.SnapshotImage) error {
	// Close takes the locks of all columns too, after openMu; holding openMu here orders both
	db.openMu.Lock()
	defer db.openMu.Unlock()

	if db.closed.Load() {
		return errClosed
	}

	cols := db.openColumns()
	slices.SortFunc(cols, func(a, b *Column) int {
		return cmp.Or(cmp.Compare(a.bucket, b.bucket), cmp.Compare(a.name, b.name))
	})

	for _, c := range cols {
		c.mu.Lock()
		defer c.mu.Unlock()
	}

	// the head and the dictionary change without the lock of the column; the order of the locks is that of a
	// compaction: column, head, dictionary
	for _, c := range cols {
		if c.dropped {
			continue
		}

		c.head.mu.Lock()
		defer c.head.mu.Unlock()
		if c.dict != nil {
			c.dict.mu.Lock()
			defer c.dict.mu.Unlock()
		}
	}

	for _, c := range cols {
		if c.dropped {
			continue
		}

		if err := c.cut(img); err != nil {
			return fmt.Errorf("tsdb: snapshot of %s/%s: %w", c.bucket, c.name, err)
		}
	}

	return nil
}

// cut records the files of the column. Caller holds c.mu, c.head.mu and c.dict.mu.
func (c *Column) cut(img *ndb.SnapshotImage) error {
	prefix := c.bucket + "/" + c.name + "/"

	schema, err := os.ReadFile(filepath.Join(c.dir, schemaFileName))
	if err != nil {
		return err
	}

	img.Add(prefix+schemaFileName, ndb.SnapshotBytes(schema))

	if c.dict != nil {
		if err := c.dict.ensure(); err != nil {
			return err
		}

		size := c.dict.endOff
		if c.dict.cutAt >= 0 {
			size = c.dict.cutAt
		}

		if err := holdFile(img, prefix+enumDictName, c.dict.path, size); err != nil {
			return err
		}
	}

	h := c.head
	if err := h.ensureLocked(); err != nil {
		return err
	}

	size := h.walSz
	if h.cutAt >= 0 {
		size = h.cutAt
	}

	if err := holdFile(img, prefix+headWALName, h.path, size); err != nil {
		return err
	}

	// finalized chunks are only removed or replaced as a whole
	for _, ci := range c.chunks {
		held, err := img.Hold(ci.path)
		if err != nil {
			return err
		}

		size, err := held.Size()
		if err != nil {
			return err
		}

		img.Add(prefix+filepath.Base(ci.path), held.Range(0, size))
	}

	return c.app.cut(img, prefix)
}

// holdFile adds the first size bytes of the file at path, if it exists.
func holdFile(img *ndb.SnapshotImage, name, path string, size int64) error {
	held, err := img.Hold(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return err
	}

	img.Add(name, held.Range(0, size))
	return nil
}

// cut records the open chunk: its header, whose slots a seal overwrites, and its continuation records, which a seal
// overwrites with a block, in memory, the sealed blocks from the held file, and the points, which only the memory
// holds, as the continuation record, which a Sync would append. Caller holds c.mu.
func (a *appender) cut(img *ndb.SnapshotImage, prefix string) error {
	if a.pendingPath == "" {
		return nil
	}

	header := make([]byte, a.dataOff)
	if _, err := a.c.pool.ReadAt(a.pendingPath, header, 0); err != nil {
		return fmt.Errorf("read header of the open chunk: %w", err)
	}

	records := make([]byte, a.fileEnd-a.blocksEnd)
	if len(records) > 0 {
		if _, err := a.c.pool.ReadAt(a.pendingPath, records, a.blocksEnd); err != nil {
			return fmt.Errorf("read records of the open chunk: %w", err)
		}
	}

	var unsaved []byte
	if a.mem.n > 0 {
		unsaved = appendRecord(nil, recordDelta, a.mem.n, a.mem.buf, a.masked, a.salt, a.fileEnd)
	}

	held, err := img.Hold(a.pendingPath)
	if err != nil {
		return err
	}

	img.Add(prefix+filepath.Base(a.pendingPath),
		ndb.SnapshotBytes(header),
		held.Range(a.dataOff, a.blocksEnd-a.dataOff),
		ndb.SnapshotBytes(records),
		ndb.SnapshotBytes(unsaved),
	)

	return nil
}
