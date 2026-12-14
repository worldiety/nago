// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package msgstore

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"log/slog"
	"math"
	"path/filepath"
)

// seqFloorFile is the name of the file in the store directory, which holds the
// sequence floor: no number up to it is issued again, even if no message on the
// disk proves any more that it has been issued.
//
// An open derives the next number from the highest one it finds, which is right
// as long as nothing is deleted. Once the message with the highest number is
// gone, only the floor knows that number.
const seqFloorFile = "seqfloor"

var magicNSQF = [4]byte{'N', 'S', 'Q', 'F'}

// seqFloorSize is Magic(4) + FormatMagic(4) + Version(1) + Floor(8) + CRC32(4) = 21 bytes.
const seqFloorSize = 4 + 4 + 1 + 8 + 4

func marshalSeqFloor(floor uint64) []byte {
	buf := make([]byte, 0, seqFloorSize)
	buf = append(buf, magicNAGO[:]...)
	buf = append(buf, magicNSQF[:]...)
	buf = append(buf, formatVersion)
	buf = binary.BigEndian.AppendUint64(buf, floor)
	return binary.BigEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf))
}

func unmarshalSeqFloor(buf []byte) (uint64, error) {
	if len(buf) != seqFloorSize {
		return 0, fmt.Errorf("msgstore: sequence floor has %d instead of %d bytes", len(buf), seqFloorSize)
	}
	if crc32.ChecksumIEEE(buf[:seqFloorSize-4]) != binary.BigEndian.Uint32(buf[seqFloorSize-4:]) {
		return 0, ErrCorruptCRC
	}
	if [4]byte(buf[0:4]) != magicNAGO || [4]byte(buf[4:8]) != magicNSQF || buf[8] != formatVersion {
		return 0, fmt.Errorf("msgstore: unknown format of the sequence floor: %x", buf[:9])
	}
	return binary.BigEndian.Uint64(buf[9:17]), nil
}

// loadSeqFloor returns the persisted floor, 0 if there is none, because nothing
// has been deleted yet. A damaged one is none either, so that the store opens,
// but it is reported, because numbers of deleted messages may be issued again.
func (db *DB) loadSeqFloor() uint64 {
	path := filepath.Join(db.dir, seqFloorFile)
	buf, err := db.pool.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0
	}
	var floor uint64
	if err == nil {
		floor, err = unmarshalSeqFloor(buf)
	}
	if err != nil {
		slog.Error("msgstore: sequence floor is damaged, numbers of deleted messages may be issued again",
			"file", path, "err", err)
		return 0
	}
	return floor
}

// raiseSeqFloor makes sure that seq is not issued again after a reopen. It
// returns after that is on the disk and must be called before the message with
// seq disappears. It writes only if the floor has to rise, and then up to the
// highest number issued so far, so that deleting many messages writes it once.
//
// It is the only write of the store, which is synced: without that, a power
// failure could keep the deletion and lose the floor, which was written before.
func (db *DB) raiseSeqFloor(seq uint64) error {
	db.floorMu.Lock()
	defer db.floorMu.Unlock()

	if seq <= db.floor {
		return nil
	}

	floor := max(seq, db.nextSeq.Load()-1)
	path := filepath.Join(db.dir, seqFloorFile)
	tmp := path + ".tmp"
	if err := db.pool.WriteFile(tmp, marshalSeqFloor(floor)); err != nil {
		return fmt.Errorf("msgstore: write sequence floor: %w", err)
	}
	if err := db.pool.SyncAll(tmp); err != nil {
		return fmt.Errorf("msgstore: sync sequence floor: %w", err)
	}
	if err := db.pool.Rename(tmp, path); err != nil {
		return fmt.Errorf("msgstore: replace sequence floor: %w", err)
	}
	if err := db.pool.SyncAll(db.dir); err != nil {
		return fmt.Errorf("msgstore: sync sequence floor: %w", err)
	}

	db.floor = floor
	return nil
}

// AdvanceSeq makes sure that every [Seq] issued from now on, also after a
// reopen, is greater than seq. The numbers in between count as issued and gone:
// [DB.CommittedSeq] covers them. If seq has already been issued, the next
// number does not change.
//
// Call it after opening a store, which may have lost messages at its end, with
// the highest number known elsewhere, also in the cursors of its followers:
// after a restore from a backup, or after a power failure, since Append does not
// sync. Without it, the store issues the lost numbers again for other messages,
// and a follower, whose cursor is beyond them, never sees these.
//
// This implements [ndb.SeqAdvancer].
func (db *DB) AdvanceSeq(seq Seq) error {
	if seq == math.MaxUint64 {
		return fmt.Errorf("msgstore: no number is left after %d", uint64(seq))
	}
	if db.isClosed() {
		return errClosed
	}

	// persist first: if that fails, the store goes on as if this had not been called
	if err := db.raiseSeqFloor(uint64(seq)); err != nil {
		return err
	}
	db.inflight.advance(&db.nextSeq, uint64(seq))
	return nil
}
