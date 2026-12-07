// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package msgstore_test

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"go.wdy.de/nago/pkg/ndb/msgstore"
)

// snapshotInto writes a snapshot of db into dir; between runs after the moment, before the first file is copied.
func snapshotInto(t *testing.T, db *msgstore.DB, dir string, between func()) {
	t.Helper()
	first := true
	err := db.Snapshot(context.Background(), func(name string, size int64, r io.Reader) error {
		if first {
			first = false
			if between != nil {
				between()
			}
		}

		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}

		f, err := os.Create(target)
		if err != nil {
			return err
		}

		defer f.Close()
		n, err := io.Copy(f, r)
		if err != nil {
			return err
		}

		if n != size {
			return fmt.Errorf("%s: %d of %d bytes", name, n, size)
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

func seqs(db *msgstore.DB, types ...msgstore.TypeID) []uint64 {
	var res []uint64
	for _, msg := range db.Replay(types, 1, math.MaxUint64) {
		res = append(res, uint64(msg.Seq))
	}

	return res
}

// TestSnapshot_ChangesAfterTheMoment: appends, splits, puts, deletions and a rebuild of the time index after the
// moment of a snapshot do not change it. A DeleteSeq waits until the snapshot has ended.
func TestSnapshot_ChangesAfterTheMoment(t *testing.T) {
	db, err := msgstore.Open(t.TempDir(), msgstore.Options{
		Compress:    msgstore.NoCompression,
		ShouldSplit: msgstore.SplitByCount(7),
	})
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	var trace [16]byte
	for i := range 20 {
		for _, typ := range []msgstore.TypeID{"a", "b"} {
			if _, err := db.Append(typ, trace, []byte(string(typ)+strconv.Itoa(i))); err != nil {
				t.Fatal(err)
			}
		}
	}

	if _, err := db.Put("r", trace, []byte("retained before")); err != nil {
		t.Fatal(err)
	}

	before := seqs(db, "a", "b")
	dst := filepath.Join(t.TempDir(), "copy")
	deleted := make(chan error, 1)
	snapshotInto(t, db, dst, func() {
		for i := range 20 {
			if _, err := db.Append("a", trace, []byte("after"+strconv.Itoa(i))); err != nil {
				t.Error(err)
			}
		}

		// a larger value, which overwrites the first message of the segment and more
		if _, err := db.Put("r", trace, []byte("retained after the moment, longer than before")); err != nil {
			t.Error(err)
		}

		go func() { deleted <- db.DeleteSeq("b", msgstore.Seq(before[1])) }()
	})

	if err := <-deleted; err != nil {
		t.Fatal(err)
	}

	restored, err := msgstore.Open(dst, msgstore.Options{})
	if err != nil {
		t.Fatal(err)
	}

	defer restored.Close()

	if got := seqs(restored, "a", "b"); !slices.Equal(got, before) {
		t.Fatalf("messages of the snapshot:\n\t%v\nwant\n\t%v", got, before)
	}

	opt, err := restored.Get("r")
	if err != nil {
		t.Fatal(err)
	}

	if opt.IsNone() || string(opt.Unwrap().Payload) != "retained before" {
		t.Fatalf("retained message: %v", opt)
	}

	// the restored store continues behind the newest message of the moment
	seq, err := restored.Append("a", trace, []byte("next"))
	if err != nil {
		t.Fatal(err)
	}

	if want := slices.Max(before) + 2; uint64(seq) != want { // the put of r took one sequence number
		t.Fatalf("next seq %d, want %d", seq, want)
	}

	// the time index finds the first message
	var first msgstore.Message
	for _, msg := range restored.Replay(nil, 1, math.MaxUint64) {
		first = msg
		break
	}

	if seq, err := restored.SeqForTime(first.TimeNano); err != nil || seq != first.Seq {
		t.Fatalf("time index: %d %v, want %d", seq, err, first.Seq)
	}
}

// TestSnapshot_ConcurrentWriters must be run with the race detector: a snapshot amid writers of several types holds
// exactly the messages, whose sequence numbers were handed out before its moment, without a gap.
func TestSnapshot_ConcurrentWriters(t *testing.T) {
	db, err := msgstore.Open(t.TempDir(), msgstore.Options{
		Compress:    msgstore.NoCompression,
		ShouldSplit: msgstore.SplitByCount(13),
	})
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	var written atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			var trace [16]byte
			typ := msgstore.TypeID("t" + strconv.Itoa(w))
			for {
				select {
				case <-stop:
					return
				default:
				}

				if _, err := db.Append(typ, trace, []byte("payload")); err != nil {
					t.Error(err)
					return
				}

				written.Add(1)
			}
		})
	}

	for written.Load() < 2000 {
	}

	dst := filepath.Join(t.TempDir(), "copy")
	snapshotInto(t, db, dst, nil)
	close(stop)
	wg.Wait()

	restored, err := msgstore.Open(dst, msgstore.Options{})
	if err != nil {
		t.Fatal(err)
	}

	defer restored.Close()

	got := seqs(restored)
	if len(got) < 2000 {
		t.Fatalf("only %d messages", len(got))
	}

	for i, s := range got {
		if s != uint64(i+1) {
			t.Fatalf("gap at %d: %d", i, s)
		}
	}
}
