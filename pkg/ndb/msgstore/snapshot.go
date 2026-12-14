// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package msgstore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"go.wdy.de/nago/pkg/ndb"
)

var _ ndb.Snapshotter = (*engine)(nil)

// Snapshot implements [ndb.Snapshotter].
func (e *engine) Snapshot(ctx context.Context, add ndb.SnapshotAdd) error {
	return e.db.Snapshot(ctx, add)
}

// errClosed fails a snapshot of a closed store.
var errClosed = errors.New("msgstore: store is closed")

// Snapshot calls add with the files of a consistent image of the store, named relative to its directory: every
// message, which an Append or a Put has written before the moment of the snapshot, and none after it, with the time
// index as far as it was written, like after a crash at that moment. Appends and Puts wait only while that moment is
// taken; DeleteType, DeleteSeq, DeleteThrough and RebuildTimeIndex wait until the snapshot has ended, because they
// remove or overwrite files in place.
func (db *DB) Snapshot(ctx context.Context, add ndb.SnapshotAdd) error {
	db.snapMu.Lock()
	defer db.snapMu.Unlock()

	img := ndb.NewSnapshotImage(db.dir)
	defer img.Close()

	if err := db.cut(img); err != nil {
		return err
	}

	return img.Copy(ctx, add)
}

// cut takes the moment of a snapshot: it holds every type, so that no message is written meanwhile, and records the
// segments up to their written end and the time index. Caller holds snapMu.
func (db *DB) cut(img *ndb.SnapshotImage) error {
	eventsDir := filepath.Join(db.dir, "events")
	entries, err := os.ReadDir(eventsDir)
	if err != nil {
		return fmt.Errorf("msgstore: read events dir: %w", err)
	}

	db.typesMu.Lock()
	defer db.typesMu.Unlock()

	if db.types == nil {
		return errClosed
	}

	// a type without state gets one, so that its pending segment is repaired now and not by a writer after the
	// moment, which would cut and overwrite the part of it, which the image refers to
	var names []string
	for _, e := range entries {
		if !e.IsDir() || !ndb.ValidTypeID(e.Name()) {
			continue
		}

		if _, ok := db.types[TypeID(e.Name())]; !ok {
			if _, err := db.newTypeStateLocked(TypeID(e.Name())); err != nil {
				return err
			}
		}

		names = append(names, e.Name())
	}

	sort.Strings(names)
	for _, name := range names {
		ts := db.types[TypeID(name)]
		ts.mu.Lock()
		defer ts.mu.Unlock()
	}

	for _, name := range names {
		if err := db.cutType(img, name, db.types[TypeID(name)]); err != nil {
			return err
		}
	}

	// no deletion runs, but AdvanceSeq may, hence the bytes and not the file
	db.floorMu.Lock()
	if db.floor > 0 {
		img.Add(seqFloorFile, ndb.SnapshotBytes(marshalSeqFloor(db.floor)))
	}
	db.floorMu.Unlock()

	return db.cutTimeIndex(img)
}

// cutType records the segments of a type. The finalized ones do not change until the snapshot ends. The pending one
// may be renamed by a split and its first message may be overwritten by a Put, thus the image holds the file and
// keeps the beginning in memory. Caller holds ts.mu.
func (db *DB) cutType(img *ndb.SnapshotImage, name string, ts *typeState) error {
	segments, err := listSegments(ts.dir)
	if err != nil {
		return fmt.Errorf("msgstore: list segments: %w", err)
	}

	for _, seg := range segments {
		rel := "events/" + name + "/" + filepath.Base(seg.path)
		if !seg.isPending() {
			info, err := os.Stat(seg.path)
			if err != nil {
				return fmt.Errorf("msgstore: stat segment: %w", err)
			}

			img.Add(rel, ndb.SnapshotRange(seg.path, 0, info.Size()))
			continue
		}

		held, err := img.Hold(seg.path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}

			return fmt.Errorf("msgstore: hold pending segment: %w", err)
		}

		var size int64
		if seg.path == ts.seg.path {
			size = ts.writeOffset
		} else if size, err = held.Size(); err != nil {
			return err
		}

		head, err := db.segmentHead(seg.path, size)
		if err != nil {
			return err
		}

		img.Add(rel, ndb.SnapshotBytes(head), held.Range(int64(len(head)), size-int64(len(head))))
	}

	return nil
}

// segmentHead reads the header of the segment and its first message, which a Put overwrites in place, but at most
// size bytes.
func (db *DB) segmentHead(path string, size int64) ([]byte, error) {
	end := min(int64(segHeaderSize), size)
	if size >= segHeaderSize+msgFrameOverhead {
		var frame [msgFrameOverhead]byte
		if _, err := db.pool.ReadAt(path, frame[:], segHeaderSize); err != nil {
			return nil, fmt.Errorf("msgstore: read first message: %w", err)
		}

		if [8]byte(frame[0:8]) == syncMarker {
			inner := int64(binary.BigEndian.Uint32(frame[8:12]))
			end = min(size, segHeaderSize+msgFrameOverhead+inner)
		}
	}

	head := make([]byte, end)
	if _, err := db.pool.ReadAt(path, head, 0); err != nil {
		return nil, fmt.Errorf("msgstore: read segment head: %w", err)
	}

	return head, nil
}

// cutTimeIndex writes the buffered entries of the time index and records its files with their sizes. The files are
// only appended to until the snapshot ends. Caller holds every typeState.mu, so that no entry of a message after the
// moment is written meanwhile.
func (db *DB) cutTimeIndex(img *ndb.SnapshotImage) error {
	ti := db.tindex
	ti.mu.Lock()
	defer ti.mu.Unlock()

	if err := ti.flushLocked(); err != nil {
		return err
	}

	return filepath.WalkDir(ti.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			return err
		}

		if d.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(db.dir, path)
		if err != nil {
			return err
		}

		size := ti.curOffset
		if path != ti.curPath {
			info, err := d.Info()
			if err != nil {
				return err
			}

			size = info.Size()
		}

		img.Add(filepath.ToSlash(rel), ndb.SnapshotRange(path, 0, size))
		return nil
	})
}
