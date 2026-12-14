// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package msgstore

import (
	"errors"
	"fmt"
)

// DeleteThrough removes every message of typeID with a number up to and
// including seq. Afterwards no file of the store contains their payload any
// more. An unknown type or one without such messages is no error.
//
// A segment file, whose messages all go, is removed, also the pending one: the
// next append starts a new one. In the others, the messages turn into tombstones
// like with [DB.DeleteSeq], with one pass over the file. Such a segment keeps its
// size until its last message goes. Unreadable bytes before the first remaining
// message are overwritten too, since they may be a deleted message, whose
// tombstone a power failure has torn.
//
// The numbers are not issued again, also not after a reopen. The entries of the
// time index stay, they contain no payload.
//
// After a crash, each message is either whole or gone, and another call finishes
// the job. An error means that a file could not be removed or overwritten, or
// not be read to the end. The other segments are done nevertheless, and another
// call tries the rest again.
//
// Appends to the type wait meanwhile, other types do not. It waits for a running
// [DB.Snapshot]. A concurrent [DB.Replay] may miss the deleted messages, but no
// other.
//
// A value, which a [DB.Put] has overwritten, is no message any more: if it was
// longer, its rest stays behind the new one until the type is used the first time
// after a reopen, or until the new value is deleted too.
//
// This implements [ndb.RangePruner].
func (db *DB) DeleteThrough(typeID TypeID, seq Seq) error {
	db.snapMu.RLock()
	defer db.snapMu.RUnlock()

	ts, err := db.lockStoredTypeState(typeID)
	if err != nil || ts == nil {
		return err
	}
	defer db.unlockTypeState(typeID, ts)

	if seq == 0 {
		return nil // no message has it
	}

	segments, err := listSegments(ts.dir)
	if err != nil {
		return fmt.Errorf("msgstore: list segments: %w", err)
	}

	// the last message goes, and with it the pending segment, if it has any. Otherwise, both stay as they are.
	ts.stale = ts.lastSeq <= uint64(seq)

	var errs []error
	for _, seg := range segments {
		if seg.minSeq > uint64(seq) {
			continue
		}

		current := seg.path == ts.seg.path
		switch {
		case current && ts.writeOffset <= segHeaderSize:
			continue // nothing written yet
		case current && ts.lastSeq <= uint64(seq):
			errs = append(errs, db.removeSegment(seg, ts.lastSeq))
		case !seg.isPending() && seg.maxSeq <= uint64(seq):
			errs = append(errs, db.removeSegment(seg, seg.maxSeq))
		default:
			remains, err := db.tombstoneThrough(seg.path, seq)
			if err == nil && !remains {
				// the others were tombstones before
				err = db.removeSegment(seg, seg.maxSeq)
			}
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// removeSegment removes the file of a segment, whose messages have numbers up to last. Caller holds typeState.mu.
func (db *DB) removeSegment(seg segmentFile, last uint64) error {
	if err := db.raiseSeqFloor(last); err != nil {
		return err
	}
	if err := db.pool.Remove(seg.path); err != nil {
		return fmt.Errorf("msgstore: remove segment: %w", err)
	}
	return nil
}

// tombstoneThrough overwrites the messages of a segment file up to seq and the unreadable bytes before the first
// remaining one with tombstones, and reports whether a message remains. Caller holds typeState.mu.
func (db *DB) tombstoneThrough(path string, seq Seq) (remains bool, err error) {
	var writeErr error
	end := int64(segHeaderSize) // of the last valid message
	scanErr := scanSegment(db.pool, path, db.opts.MaxMessageSize, func(offset int64, msg Message) bool {
		if !remains && offset > end {
			if writeErr = db.eraseBytes(path, end, offset); writeErr != nil {
				return false
			}
		}
		end = offset + frameSize(msg)

		switch {
		case msg.IsTombstone():
		case msg.Seq > seq:
			remains = true
		default:
			if writeErr = db.raiseSeqFloor(uint64(msg.Seq)); writeErr == nil {
				writeErr = writeTombstone(db.pool, path, offset, msg)
			}
		}
		return writeErr == nil
	})
	return remains, errors.Join(scanErr, writeErr)
}

// eraseBytes overwrites the range of a segment file from start up to end with tombstones, as large as a reader accepts
// them, and a rest, which is too small for one, with zeros.
func (db *DB) eraseBytes(path string, start, end int64) error {
	const overhead = msgFrameOverhead + msgFixedSize
	for start < end {
		size := min(end-start, overhead+min(db.opts.MaxMessageSize, 1<<20))
		data := make([]byte, size)
		if size >= overhead {
			data = MarshalBinary(&Message{Encoding: EncodingRaw, Payload: data[overhead:]})
		}
		if _, err := db.pool.WriteAt(path, data, start); err != nil {
			return fmt.Errorf("msgstore: erase unreadable bytes: %w", err)
		}
		start += size
	}
	return nil
}
