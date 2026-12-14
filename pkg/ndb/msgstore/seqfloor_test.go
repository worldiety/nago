// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package msgstore_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/pkg/ndb/msgstore"
)

// openStore opens the store in dir with segments of at most perSegment messages, 0 for a single one.
func openStore(t *testing.T, dir string, perSegment uint64) *msgstore.DB {
	t.Helper()
	opts := msgstore.Options{
		Compress:    msgstore.NoCompression,
		ShouldSplit: func(msgstore.SegmentInfo) bool { return false },
	}
	if perSegment > 0 {
		opts.ShouldSplit = msgstore.SplitByCount(perSegment)
	}

	db, err := msgstore.Open(dir, opts)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })
	return db
}

// payloadOf is a payload, which no other message of a test contains.
func payloadOf(typ msgstore.TypeID, i int) []byte {
	return fmt.Appendf(nil, "<payload %s %d>", typ, i)
}

// appendMessages appends n messages and returns their numbers.
func appendMessages(t *testing.T, db *msgstore.DB, typ msgstore.TypeID, n int) []uint64 {
	t.Helper()
	var res []uint64
	for i := range n {
		seq, err := db.Append(typ, msgstore.TraceID{}, payloadOf(typ, i))
		if err != nil {
			t.Fatal(err)
		}

		res = append(res, uint64(seq))
	}

	return res
}

// pendingSegments returns the names of the open segments of a type.
func pendingSegments(t *testing.T, dir string, typ msgstore.TypeID) []string {
	t.Helper()
	return option.Must(filepath.Glob(filepath.Join(dir, "events", string(typ), "*_.bin")))
}

// segmentNames returns the names of all segments of a type.
func segmentNames(t *testing.T, dir string, typ msgstore.TypeID) []string {
	t.Helper()
	var res []string
	for _, p := range option.Must(filepath.Glob(filepath.Join(dir, "events", string(typ), "*.bin"))) {
		res = append(res, filepath.Base(p))
	}

	return res
}

// lastSeq returns the number of the message, which Get returns, 0 for none. A tombstone is an error.
func lastSeq(t *testing.T, db *msgstore.DB, typ msgstore.TypeID) uint64 {
	t.Helper()
	opt, err := db.Get(typ)
	if err != nil {
		t.Fatal(err)
	}

	if opt.IsNone() {
		return 0
	}

	msg := opt.Unwrap()
	if msg.IsTombstone() {
		t.Error("Get returned a tombstone")
	}

	return uint64(msg.Seq)
}

func TestSeqIsNotReissuedAfterADeletion(t *testing.T) {
	// a has 1, 2, 3 and b has 4, 5, 6
	tests := []struct {
		name   string
		delete func(db *msgstore.DB) error
		left   []uint64
	}{
		{"nothing", func(db *msgstore.DB) error { return nil }, []uint64{1, 2, 3, 4, 5, 6}},
		{"a message in the middle", func(db *msgstore.DB) error { return db.DeleteSeq("a", 2) }, []uint64{1, 3, 4, 5, 6}},
		{"the highest message", func(db *msgstore.DB) error { return db.DeleteSeq("b", 6) }, []uint64{1, 2, 3, 4, 5}},
		{"the highest messages", func(db *msgstore.DB) error {
			return errors.Join(db.DeleteSeq("b", 5), db.DeleteSeq("b", 6))
		}, []uint64{1, 2, 3, 4}},
		{"a type with lower messages", func(db *msgstore.DB) error { return db.DeleteType("a") }, []uint64{4, 5, 6}},
		{"the type with the highest message", func(db *msgstore.DB) error { return db.DeleteType("b") }, []uint64{1, 2, 3}},
		{"every type", func(db *msgstore.DB) error {
			return errors.Join(db.DeleteType("a"), db.DeleteType("b"))
		}, nil},
		{"through a lower message", func(db *msgstore.DB) error { return db.DeleteThrough("b", 4) }, []uint64{1, 2, 3, 5, 6}},
		{"through the highest message", func(db *msgstore.DB) error { return db.DeleteThrough("b", 6) }, []uint64{1, 2, 3}},
		{"through a number never issued", func(db *msgstore.DB) error {
			return db.DeleteThrough("b", math.MaxUint64)
		}, []uint64{1, 2, 3}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, 2)
			appendMessages(t, db, "a", 3)
			appendMessages(t, db, "b", 3)
			option.MustZero(tt.delete(db))
			option.MustZero(db.Close())

			db = openStore(t, dir, 2)
			if got := db.CommittedSeq(); got != 6 {
				t.Errorf("CommittedSeq after the reopen: %d, want 6", got)
			}

			if got := seqs(db); !slices.Equal(got, tt.left) {
				t.Errorf("messages after the reopen: %v, want %v", got, tt.left)
			}

			if got := appendMessages(t, db, "c", 1); got[0] != 7 {
				t.Errorf("next number after the reopen: %d, want 7", got[0])
			}
		})
	}
}

func TestReopenWithATombstoneAtTheEnd(t *testing.T) {
	tests := []struct {
		name    string
		deleted []uint64
		last    uint64 // what Get returns before the next message
		left    []uint64
	}{
		{"none", nil, 5, []uint64{1, 2, 3, 4, 5}},
		{"first", []uint64{1}, 5, []uint64{2, 3, 4, 5}},
		{"last", []uint64{5}, 4, []uint64{1, 2, 3, 4}},
		{"last two", []uint64{5, 4}, 3, []uint64{1, 2, 3}},
		{"all of the pending segment", []uint64{5, 4, 3}, 2, []uint64{1, 2}},
		{"all", []uint64{5, 4, 3, 2, 1}, 0, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 1_2 or 0_2 is finalized, 3, 4 and 5 are in the pending segment
			dir := t.TempDir()
			db := openStore(t, dir, 2)
			appendMessages(t, db, "a", 3)
			option.MustZero(db.Close())
			db = openStore(t, dir, 0)
			appendMessages(t, db, "a", 2)

			for _, seq := range tt.deleted {
				option.MustZero(db.DeleteSeq("a", msgstore.Seq(seq)))
			}

			if got := lastSeq(t, db, "a"); got != tt.last {
				t.Errorf("Get before the reopen: %d, want %d", got, tt.last)
			}

			option.MustZero(db.Close())

			// every append splits from now on
			db = openStore(t, dir, 1)
			if got := lastSeq(t, db, "a"); got != tt.last {
				t.Errorf("Get after the reopen: %d, want %d", got, tt.last)
			}

			want := slices.Concat(tt.left, []uint64{6, 7})
			if got := appendMessages(t, db, "a", 2); !slices.Equal(got, []uint64{6, 7}) {
				t.Errorf("new numbers: %v, want 6 and 7", got)
			}

			if got := seqs(db, "a"); !slices.Equal(got, want) {
				t.Errorf("messages: %v, want %v", got, want)
			}

			if got := pendingSegments(t, dir, "a"); len(got) != 1 {
				t.Errorf("pending segments: %v, want one", got)
			}

			option.MustZero(db.Close())
			db = openStore(t, dir, 1)
			if got := seqs(db, "a"); !slices.Equal(got, want) {
				t.Errorf("messages after another reopen: %v, want %v", got, want)
			}

			if got := lastSeq(t, db, "a"); got != 7 {
				t.Errorf("Get after another reopen: %d, want 7", got)
			}
		})
	}
}

// corrupt changes the payload of a message in its segment file, so that its checksum fails.
func corrupt(t *testing.T, dir string, typ msgstore.TypeID, payload []byte) {
	t.Helper()
	for _, name := range segmentNames(t, dir, typ) {
		path := filepath.Join(dir, "events", string(typ), name)
		data := option.Must(os.ReadFile(path))
		if i := bytes.Index(data, payload); i >= 0 {
			data[i] ^= 0xFF
			option.MustZero(os.WriteFile(path, data, 0644))
			return
		}
	}

	t.Fatalf("payload %q not found", payload)
}

func TestReopenKeepsTheMessagesBehindACorruptOne(t *testing.T) {
	tests := []struct {
		name string
		use  func(t *testing.T, db *msgstore.DB)
		want []uint64
	}{
		{"nothing", func(t *testing.T, db *msgstore.DB) {}, []uint64{1, 2, 4, 5}},
		{"Get", func(t *testing.T, db *msgstore.DB) {
			if got := lastSeq(t, db, "a"); got != 5 {
				t.Errorf("Get: %d, want 5", got)
			}
		}, []uint64{1, 2, 4, 5}},
		{"Append", func(t *testing.T, db *msgstore.DB) {
			appendMessages(t, db, "a", 1)
			if got := lastSeq(t, db, "a"); got != 6 {
				t.Errorf("Get: %d, want 6", got)
			}
		}, []uint64{1, 2, 4, 5, 6}},
		{"Snapshot", func(t *testing.T, db *msgstore.DB) {
			snapshotInto(t, db, filepath.Join(t.TempDir(), "copy"), nil)
		}, []uint64{1, 2, 4, 5}},
		{"DeleteSeq of the last", func(t *testing.T, db *msgstore.DB) {
			option.MustZero(db.DeleteSeq("a", 5))
		}, []uint64{1, 2, 4}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, 0)
			appendMessages(t, db, "a", 5)
			option.MustZero(db.Close())
			corrupt(t, dir, "a", payloadOf("a", 2))

			db = openStore(t, dir, 0)
			tt.use(t, db)
			if got := seqs(db, "a"); !slices.Equal(got, tt.want) {
				t.Errorf("messages: %v, want %v", got, tt.want)
			}

			option.MustZero(db.Close())
			db = openStore(t, dir, 0)
			if got := seqs(db, "a"); !slices.Equal(got, tt.want) {
				t.Errorf("messages after a reopen: %v, want %v", got, tt.want)
			}

			if got := appendMessages(t, db, "b", 1); got[0] < 6 {
				t.Errorf("number %d is issued again", got[0])
			}
		})
	}
}

// TestReplayFollowsTheSplitOfItsSegment splits the pending segment, which a running replay reads, which renames it.
func TestReplayFollowsTheSplitOfItsSegment(t *testing.T) {
	for _, at := range []uint64{1, 4, 7, 10} {
		t.Run(fmt.Sprintf("after message %d", at), func(t *testing.T) {
			split := false
			db, err := msgstore.Open(t.TempDir(), msgstore.Options{
				Compress:    msgstore.NoCompression,
				ShouldSplit: func(msgstore.SegmentInfo) bool { return split },
			})
			if err != nil {
				t.Fatal(err)
			}

			defer db.Close()
			want := appendMessages(t, db, "a", 10)

			var got []uint64
			for _, msg := range db.Replay(nil, 1, math.MaxUint64) {
				got = append(got, uint64(msg.Seq))
				if uint64(msg.Seq) == at {
					split = true
					appendMessages(t, db, "a", 2)
					split = false
				}
			}

			if !slices.Equal(got, want) {
				t.Fatalf("replay: %v, want %v", got, want)
			}
		})
	}
}

// TestAppendAfterAFailedSplit lets the split fail after it has finalized the segment: the next append must not go into
// the finalized one, whose name excludes its number.
func TestAppendAfterAFailedSplit(t *testing.T) {
	dir := t.TempDir()
	split := false
	opts := msgstore.Options{
		Compress:    msgstore.NoCompression,
		ShouldSplit: func(msgstore.SegmentInfo) bool { return split },
	}
	db := option.Must(msgstore.Open(dir, opts))
	t.Cleanup(func() { _ = db.Close() })
	appendMessages(t, db, "a", 3)

	block := filepath.Join(dir, "events", "a", "4_.bin")
	option.MustZero(os.Mkdir(block, 0755))
	split = true
	if _, err := db.Append("a", msgstore.TraceID{}, nil); err == nil {
		t.Fatal("the split has not failed")
	}

	split = false
	option.MustZero(os.Remove(block))
	if got := lastSeq(t, db, "a"); got != 3 {
		t.Errorf("Get after the failed split: %d, want 3", got)
	}

	next := appendMessages(t, db, "a", 2)
	want := append([]uint64{1, 2, 3}, next...)
	if got := seqs(db, "a"); !slices.Equal(got, want) {
		t.Errorf("messages: %v, want %v", got, want)
	}

	var got []uint64
	for _, msg := range db.Replay(nil, msgstore.Seq(next[0]), math.MaxUint64) {
		got = append(got, uint64(msg.Seq))
	}

	if !slices.Equal(got, next) {
		t.Errorf("messages from %d on: %v, want %v", next[0], got, next)
	}
}

// TestOpenFailsIfTheHighestSeqIsUnknown replaces the pending segment by a link to itself, which no one can open.
func TestOpenFailsIfTheHighestSeqIsUnknown(t *testing.T) {
	dir := t.TempDir()
	db := openStore(t, dir, 0)
	appendMessages(t, db, "a", 3)
	option.MustZero(db.Close())

	path := pendingSegments(t, dir, "a")[0]
	option.MustZero(os.Rename(path, path+".away"))
	option.MustZero(os.Symlink(filepath.Base(path), path))
	if db, err := msgstore.Open(dir, msgstore.Options{}); err == nil {
		seq, _ := db.Append("b", msgstore.TraceID{}, nil)
		db.Close()
		t.Fatalf("opened and issued %d, but 1 to 3 are issued", seq)
	}

	option.MustZero(os.Remove(path))
	option.MustZero(os.Rename(path+".away", path))
	db = openStore(t, dir, 0)
	if got := appendMessages(t, db, "b", 1); got[0] != 4 {
		t.Fatalf("next number %d, want 4", got[0])
	}
}

func TestAdvanceSeq(t *testing.T) {
	// 1, 2 and 3 are issued before
	tests := []struct {
		name    string
		advance []msgstore.Seq
		next    uint64
	}{
		{"not at all", nil, 4},
		{"zero", []msgstore.Seq{0}, 4},
		{"lower", []msgstore.Seq{2}, 4},
		{"the last one", []msgstore.Seq{3}, 4},
		{"the next one", []msgstore.Seq{4}, 5},
		{"far ahead", []msgstore.Seq{1000}, 1001},
		{"ahead and back", []msgstore.Seq{1000, 10}, 1001},
		{"step by step", []msgstore.Seq{10, 1000}, 1001},
	}

	for _, tt := range tests {
		for _, reopen := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, reopen %v", tt.name, reopen), func(t *testing.T) {
				dir := t.TempDir()
				db := openStore(t, dir, 0)
				appendMessages(t, db, "a", 3)
				for _, seq := range tt.advance {
					option.MustZero(db.AdvanceSeq(seq))
				}

				if reopen {
					option.MustZero(db.Close())
					db = openStore(t, dir, 0)
				}

				if got := uint64(db.CommittedSeq()); got != tt.next-1 {
					t.Errorf("CommittedSeq: %d, want %d", got, tt.next-1)
				}

				if got := appendMessages(t, db, "a", 1); got[0] != tt.next {
					t.Errorf("next number: %d, want %d", got[0], tt.next)
				}

				if got := uint64(db.CommittedSeq()); got != tt.next {
					t.Errorf("CommittedSeq after the append: %d, want %d", got, tt.next)
				}

				if got := seqs(db); !slices.Equal(got, []uint64{1, 2, 3, tt.next}) {
					t.Errorf("messages: %v", got)
				}
			})
		}
	}
}

func TestAdvanceSeqRefusesTheLastNumber(t *testing.T) {
	for _, tt := range []struct {
		seq msgstore.Seq
		ok  bool
	}{{math.MaxUint64, false}, {math.MaxUint64 - 1, true}} {
		dir := t.TempDir()
		db := openStore(t, dir, 0)
		if err := db.AdvanceSeq(tt.seq); (err == nil) != tt.ok {
			t.Errorf("AdvanceSeq(%d): %v", tt.seq, err)
		}

		want := uint64(1)
		if tt.ok {
			want = math.MaxUint64
		}

		if got := appendMessages(t, db, "a", 1); got[0] != want {
			t.Errorf("next number after AdvanceSeq(%d): %d, want %d", tt.seq, got[0], want)
		}
	}
}

// TestAdvanceSeqAfterALostTail loses the last messages like a power failure, whose numbers are known elsewhere.
func TestAdvanceSeqAfterALostTail(t *testing.T) {
	for _, advance := range []bool{false, true} {
		t.Run(fmt.Sprintf("advance %v", advance), func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, 0)
			appendMessages(t, db, "a", 5)
			option.MustZero(db.Close())
			path := pendingSegments(t, dir, "a")[0]
			option.MustZero(os.Truncate(path, option.Must(os.Stat(path)).Size()*3/5))

			want := uint64(3) // issued a second time
			db = openStore(t, dir, 0)
			if advance {
				option.MustZero(db.AdvanceSeq(5))
				want = 6
			}

			if got := appendMessages(t, db, "a", 1); got[0] != want {
				t.Errorf("next number: %d, want %d", got[0], want)
			}
		})
	}
}

func TestClosedStoreRefusesWrites(t *testing.T) {
	tests := []struct {
		name string
		do   func(db *msgstore.DB) error
	}{
		{"AdvanceSeq", func(db *msgstore.DB) error { return db.AdvanceSeq(100) }},
		{"Append", func(db *msgstore.DB) error { _, err := db.Append("a", msgstore.TraceID{}, nil); return err }},
		{"DeleteSeq", func(db *msgstore.DB) error { return db.DeleteSeq("a", 1) }},
		{"DeleteThrough", func(db *msgstore.DB) error { return db.DeleteThrough("a", 1) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := openStore(t, t.TempDir(), 0)
			appendMessages(t, db, "a", 1)
			if err := tt.do(db); err != nil {
				t.Errorf("open: %v", err)
			}

			option.MustZero(db.Close())
			if err := tt.do(db); err == nil {
				t.Error("closed: no error")
			}
		})
	}
}

func TestSeqFloorFile(t *testing.T) {
	floorFile := func(dir string) string { return filepath.Join(dir, "seqfloor") }
	tests := []struct {
		name   string
		change func(t *testing.T, path string)
		next   uint64 // 4 if the floor counts, 3 if the number of the deleted message is issued again
		log    string
	}{
		{"intact", func(t *testing.T, path string) {}, 4, "seqFloor=3"},
		{"missing", func(t *testing.T, path string) { option.MustZero(os.Remove(path)) }, 3, "seqFloor=0"},
		{"empty", func(t *testing.T, path string) { option.MustZero(os.WriteFile(path, nil, 0644)) }, 3, "floor is damaged"},
		{"short", func(t *testing.T, path string) {
			option.MustZero(os.Truncate(path, option.Must(os.Stat(path)).Size()-1))
		}, 3, "floor is damaged"},
		{"one bit changed", func(t *testing.T, path string) {
			data := option.Must(os.ReadFile(path))
			data[len(data)-5] ^= 0x40
			option.MustZero(os.WriteFile(path, data, 0644))
		}, 3, "floor is damaged"},
		{"unreadable", func(t *testing.T, path string) {
			option.MustZero(os.Remove(path))
			option.MustZero(os.Symlink(filepath.Base(path), path))
		}, 3, "floor is damaged"},
		{"a crash before the rename", func(t *testing.T, path string) {
			option.MustZero(os.WriteFile(path+".tmp", []byte("NAGO"), 0644))
		}, 4, "seqFloor=3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, 0)
			appendMessages(t, db, "a", 3)
			if _, err := os.Stat(floorFile(dir)); !os.IsNotExist(err) {
				t.Errorf("a store without deletions has a floor: %v", err)
			}

			option.MustZero(db.DeleteSeq("a", 3))
			option.MustZero(db.Close())
			tt.change(t, floorFile(dir))

			var log bytes.Buffer
			logger := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			db = openStore(t, dir, 0)
			slog.SetDefault(logger)
			if !strings.Contains(log.String(), tt.log) {
				t.Errorf("log without %q: %s", tt.log, log.String())
			}

			if got := appendMessages(t, db, "a", 1); got[0] != tt.next {
				t.Errorf("next number: %d, want %d", got[0], tt.next)
			}

			// the next deletion replaces whatever is there
			option.MustZero(db.DeleteSeq("a", msgstore.Seq(tt.next)))
			option.MustZero(db.Close())
			db = openStore(t, dir, 0)
			if got := appendMessages(t, db, "a", 1); got[0] != tt.next+1 {
				t.Errorf("next number after another deletion: %d, want %d", got[0], tt.next+1)
			}
		})
	}
}

// TestSeqFloorIsWrittenOnlyToRise observes the file by its identity, since each write replaces it.
func TestSeqFloorIsWrittenOnlyToRise(t *testing.T) {
	dir := t.TempDir()
	db := openStore(t, dir, 0)
	appendMessages(t, db, "a", 10)
	option.MustZero(db.DeleteSeq("a", 1))
	before := option.Must(os.Stat(filepath.Join(dir, "seqfloor")))

	tests := []struct {
		name  string
		do    func()
		write bool
	}{
		{"Append", func() { appendMessages(t, db, "a", 1) }, false},
		{"DeleteSeq below", func() { option.MustZero(db.DeleteSeq("a", 10)) }, false},
		{"DeleteSeq above", func() { option.MustZero(db.DeleteSeq("a", 11)) }, true},
		{"AdvanceSeq below", func() { option.MustZero(db.AdvanceSeq(11)) }, false},
		{"AdvanceSeq above", func() { option.MustZero(db.AdvanceSeq(12)) }, true},
	}

	for _, tt := range tests {
		tt.do()
		after := option.Must(os.Stat(filepath.Join(dir, "seqfloor")))
		if got := !os.SameFile(before, after); got != tt.write {
			t.Errorf("%s: written %v, want %v", tt.name, got, tt.write)
		}

		before = after
	}
}

// TestDeletionNeedsTheSeqFloor keeps the floor from being written: then nothing may be deleted.
func TestDeletionNeedsTheSeqFloor(t *testing.T) {
	tests := []struct {
		name string
		do   func(db *msgstore.DB) error
		left []uint64
		next uint64
	}{
		{"DeleteSeq", func(db *msgstore.DB) error { return db.DeleteSeq("a", 3) }, []uint64{1, 2}, 4},
		{"DeleteType", func(db *msgstore.DB) error { return db.DeleteType("a") }, nil, 4},
		{"DeleteThrough a part", func(db *msgstore.DB) error { return db.DeleteThrough("a", 2) }, []uint64{3}, 4},
		{"DeleteThrough all", func(db *msgstore.DB) error { return db.DeleteThrough("a", 3) }, nil, 4},
		{"AdvanceSeq", func(db *msgstore.DB) error { return db.AdvanceSeq(10) }, []uint64{1, 2, 3}, 11},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, 0)
			appendMessages(t, db, "a", 3)

			// a directory in the place of the temporary file
			block := filepath.Join(dir, "seqfloor.tmp")
			option.MustZero(os.Mkdir(block, 0755))
			if err := tt.do(db); err == nil {
				t.Error("no error without the floor")
			}

			if got := seqs(db); !slices.Equal(got, []uint64{1, 2, 3}) {
				t.Errorf("messages without the floor: %v", got)
			}

			option.MustZero(os.Remove(block))
			option.MustZero(tt.do(db))
			if got := seqs(db); !slices.Equal(got, tt.left) {
				t.Errorf("messages with the floor: %v, want %v", got, tt.left)
			}

			if got := appendMessages(t, db, "a", 1); got[0] != tt.next {
				t.Errorf("next number: %d, want %d", got[0], tt.next)
			}
		})
	}
}

func TestSnapshot_KeepsTheSeqFloor(t *testing.T) {
	tests := []struct {
		name string
		do   func(db *msgstore.DB) error
		next uint64
	}{
		{"nothing deleted", func(db *msgstore.DB) error { return nil }, 4},
		{"DeleteSeq", func(db *msgstore.DB) error { return db.DeleteSeq("a", 3) }, 4},
		{"DeleteType", func(db *msgstore.DB) error { return db.DeleteType("a") }, 4},
		{"DeleteThrough", func(db *msgstore.DB) error { return db.DeleteThrough("a", 3) }, 4},
		{"AdvanceSeq", func(db *msgstore.DB) error { return db.AdvanceSeq(50) }, 51},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := openStore(t, t.TempDir(), 0)
			appendMessages(t, db, "a", 3)
			option.MustZero(tt.do(db))

			dst := filepath.Join(t.TempDir(), "copy")
			snapshotInto(t, db, dst, nil)
			restored := openStore(t, dst, 0)
			if got, want := seqs(restored), seqs(db); !slices.Equal(got, want) {
				t.Errorf("messages: %v, want %v", got, want)
			}

			if got := appendMessages(t, restored, "b", 1); got[0] != tt.next {
				t.Errorf("next number: %d, want %d", got[0], tt.next)
			}
		})
	}
}

// TestDeleteTypeNextToAppend deletes a type, which is written meanwhile: every number is issued once, over any number
// of reopens, and an append, which has returned after the last deletion, is kept.
func TestDeleteTypeNextToAppend(t *testing.T) {
	dir := t.TempDir()
	issued := map[uint64]bool{}
	for range 5 {
		db := openStore(t, dir, 3)
		done := make(chan error)
		go func() {
			for range 20 {
				if err := db.DeleteType("a"); err != nil {
					done <- err
					return
				}
			}

			done <- nil
		}()

		for i, running := 0, true; running || i < 10; i++ {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}

				running, i = false, 0
			default:
			}

			for _, seq := range appendMessages(t, db, "a", 1) {
				if issued[seq] {
					t.Fatalf("number %d is issued again", seq)
				}

				issued[seq] = true
			}
		}

		if got := seqs(db, "a"); len(got) < 10 || !slices.IsSorted(got) {
			t.Fatalf("messages after the last deletion: %v", got)
		}

		want := seqs(db, "a")
		option.MustZero(db.Close())
		db = openStore(t, dir, 3)
		if got := seqs(db, "a"); !slices.Equal(got, want) {
			t.Fatalf("messages after the reopen: %v, want %v", got, want)
		}

		option.MustZero(db.DeleteType("a"))
		option.MustZero(db.Close())
	}
}

func TestDeleteTypeRefusesAnInvalidType(t *testing.T) {
	for _, tt := range []struct {
		typ  msgstore.TypeID
		ok   bool
		left int
	}{{"", false, 4}, {"a/b", false, 4}, {"unknown", true, 4}, {"a", true, 2}} {
		db := openStore(t, t.TempDir(), 0)
		appendMessages(t, db, "a", 2)
		appendMessages(t, db, "b", 2)
		if err := db.DeleteType(tt.typ); (err == nil) != tt.ok {
			t.Errorf("DeleteType(%q): %v", tt.typ, err)
		}

		if got := seqs(db); len(got) != tt.left {
			t.Errorf("messages after DeleteType(%q): %v", tt.typ, got)
		}
	}
}
