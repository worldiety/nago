// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package msgstore_test

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/pkg/ndb/msgstore"
)

// readTree returns the content of every file below dir by its path relative to dir.
func readTree(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	res := map[string][]byte{}
	option.MustZero(filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		res[option.Must(filepath.Rel(dir, path))] = option.Must(os.ReadFile(path))
		return nil
	}))

	return res
}

func writeTree(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, data := range files {
		path := filepath.Join(dir, name)
		option.MustZero(os.MkdirAll(filepath.Dir(path), 0755))
		option.MustZero(os.WriteFile(path, data, 0644))
	}
}

// appendAlternating appends n messages to a and n to b: a gets the odd numbers from 1 on and b the even ones.
func appendAlternating(t *testing.T, db *msgstore.DB, n int) {
	t.Helper()
	for i := range n {
		for _, typ := range []msgstore.TypeID{"a", "b"} {
			option.Must(db.Append(typ, msgstore.TraceID{}, payloadOf(typ, i)))
		}
	}
}

// checkMessages compares every message of a and b with those of appendAlternating, of which only the ones of a above
// cut are left, and looks for the payloads in all files.
func checkMessages(t *testing.T, db *msgstore.DB, dir string, n int, cut uint64) {
	t.Helper()
	type message struct {
		typ     msgstore.TypeID
		seq     msgstore.Seq
		payload string
	}

	var want []message
	files := readTree(t, dir)
	for i := range n {
		for k, typ := range []msgstore.TypeID{"a", "b"} {
			m := message{typ, msgstore.Seq(2*i + k + 1), string(payloadOf(typ, i))}
			left := typ == "b" || uint64(m.seq) > cut
			if left {
				want = append(want, m)
			}

			found := false
			for name, data := range files {
				if bytes.Contains(data, []byte(m.payload)) {
					found = true
					if !left {
						t.Errorf("%s still contains the payload of message %d", name, m.seq)
					}
				}
			}

			if left && !found {
				t.Errorf("the payload of message %d is gone", m.seq)
			}
		}
	}

	var got []message
	for typ, msg := range db.Replay([]msgstore.TypeID{"a", "b"}, 1, math.MaxUint64) {
		got = append(got, message{typ, msg.Seq, string(msg.Payload)})
	}

	if !slices.Equal(got, want) {
		t.Errorf("messages:\n%v\nwant\n%v", got, want)
	}

	wantLast := uint64(2*n - 1)
	if cut >= wantLast {
		wantLast = 0
	}

	if got := lastSeq(t, db, "a"); got != wantLast {
		t.Errorf("Get: %d, want %d", got, wantLast)
	}
}

func TestDeleteThrough(t *testing.T) {
	// a has 1, 3, ... 19 in the segments 0_5, 6_11, 12_17 and 18_ or in a single pending one
	tests := []struct {
		cut      uint64
		segments []string // with three messages each
		single   []string // with all in one
	}{
		{0, []string{"0_5.bin", "12_17.bin", "18_.bin", "6_11.bin"}, []string{"0_.bin"}},
		{1, []string{"0_5.bin", "12_17.bin", "18_.bin", "6_11.bin"}, []string{"0_.bin"}},
		{4, []string{"0_5.bin", "12_17.bin", "18_.bin", "6_11.bin"}, []string{"0_.bin"}},
		{5, []string{"12_17.bin", "18_.bin", "6_11.bin"}, []string{"0_.bin"}},
		{6, []string{"12_17.bin", "18_.bin", "6_11.bin"}, []string{"0_.bin"}},
		{8, []string{"12_17.bin", "18_.bin", "6_11.bin"}, []string{"0_.bin"}},
		{11, []string{"12_17.bin", "18_.bin"}, []string{"0_.bin"}},
		{17, []string{"18_.bin"}, []string{"0_.bin"}},
		{18, []string{"18_.bin"}, []string{"0_.bin"}},
		{19, nil, nil},
		{20, nil, nil},
		{1000, nil, nil},
		{math.MaxUint64, nil, nil},
	}

	for _, tt := range tests {
		for _, perSegment := range []uint64{3, 0} {
			for _, reopen := range []bool{false, true} {
				t.Run(fmt.Sprintf("through %d, %d per segment, reopen %v", tt.cut, perSegment, reopen), func(t *testing.T) {
					dir := t.TempDir()
					db := openStore(t, dir, perSegment)
					appendAlternating(t, db, 10)
					checkMessages(t, db, dir, 10, 0)
					if reopen {
						option.MustZero(db.Close())
						db = openStore(t, dir, perSegment)
					}

					option.MustZero(db.DeleteThrough("a", msgstore.Seq(tt.cut)))
					want := tt.segments
					if perSegment == 0 {
						want = tt.single
					}

					if got := segmentNames(t, dir, "a"); !slices.Equal(got, want) {
						t.Errorf("segments: %v, want %v", got, want)
					}

					checkMessages(t, db, dir, 10, tt.cut)
					option.MustZero(db.DeleteThrough("a", msgstore.Seq(tt.cut))) // nothing left to do
					checkMessages(t, db, dir, 10, tt.cut)

					option.MustZero(db.Close())
					db = openStore(t, dir, perSegment)
					checkMessages(t, db, dir, 10, tt.cut)
					if got := db.CommittedSeq(); got != 20 {
						t.Errorf("CommittedSeq: %d, want 20", got)
					}

					// the type goes on, also with splits
					left := seqs(db, "a")
					if got := appendMessages(t, db, "a", 7); !slices.Equal(got, []uint64{21, 22, 23, 24, 25, 26, 27}) {
						t.Errorf("new numbers: %v", got)
					}

					option.MustZero(db.Close())
					db = openStore(t, dir, perSegment)
					if got, want := seqs(db, "a"), append(left, 21, 22, 23, 24, 25, 26, 27); !slices.Equal(got, want) {
						t.Errorf("messages after new ones: %v, want %v", got, want)
					}

					if got := pendingSegments(t, dir, "a"); len(got) != 1 {
						t.Errorf("pending segments: %v, want one", got)
					}
				})
			}
		}
	}
}

func TestDeleteThroughOfAType(t *testing.T) {
	tests := []struct {
		typ   msgstore.TypeID
		ok    bool
		left  []uint64
		types []string
	}{
		{"a", true, []uint64{2, 4}, []string{"a", "b"}},
		{"unknown", true, []uint64{1, 2, 3, 4}, []string{"a", "b"}},
		{"", false, []uint64{1, 2, 3, 4}, []string{"a", "b"}},
		{"a/../b", false, []uint64{1, 2, 3, 4}, []string{"a", "b"}},
	}

	for _, tt := range tests {
		t.Run(string(tt.typ), func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, 0)
			appendAlternating(t, db, 2)
			if err := db.DeleteThrough(tt.typ, 4); (err == nil) != tt.ok {
				t.Errorf("error: %v", err)
			}

			if got := seqs(db); !slices.Equal(got, tt.left) {
				t.Errorf("messages: %v, want %v", got, tt.left)
			}

			var types []string
			for _, e := range option.Must(os.ReadDir(filepath.Join(dir, "events"))) {
				types = append(types, e.Name())
			}

			if !slices.Equal(types, tt.types) {
				t.Errorf("types: %v, want %v", types, tt.types)
			}
		})
	}
}

// TestDeleteThroughReadsASegmentOnce deletes many messages of a segment, which keeps a few, and counts the bytes read.
func TestDeleteThroughReadsASegmentOnce(t *testing.T) {
	for _, perSegment := range []uint64{0, 1000} { // pending or finalized
		t.Run(fmt.Sprintf("%d per segment", perSegment), func(t *testing.T) {
			dir := t.TempDir()
			pool := msgstore.NewFilePool(64)
			defer pool.Close()
			db := option.Must(msgstore.Open(dir, msgstore.Options{
				Compress:    msgstore.NoCompression,
				FilePool:    pool,
				ShouldSplit: func(info msgstore.SegmentInfo) bool { return perSegment > 0 && info.MessageCount >= perSegment },
			}))
			defer db.Close()

			numbers := appendMessages(t, db, "a", 1001)
			first := filepath.Join(dir, "events", "a", segmentNames(t, dir, "a")[0])
			size := option.Must(os.Stat(first)).Size()
			before := pool.Stats().ReadBytes
			option.MustZero(db.DeleteThrough("a", msgstore.Seq(numbers[989])))
			if read := pool.Stats().ReadBytes - before; read > size {
				t.Errorf("read %d bytes of a segment of %d bytes", read, size)
			}

			if got := seqs(db); !slices.Equal(got, numbers[990:]) {
				t.Errorf("messages: %v", got)
			}
		})
	}
}

// TestDeleteThroughWithTwoPendingSegments deletes from a store, in which a version before has left a second one.
func TestDeleteThroughWithTwoPendingSegments(t *testing.T) {
	for _, tt := range []struct {
		cut      uint64
		segments []string
	}{{3, []string{"0_.bin", "12_.bin", "6_11.bin"}}, {5, []string{"12_.bin", "6_11.bin"}}, {9, []string{"12_.bin", "6_11.bin"}}} {
		t.Run(fmt.Sprintf("through %d", tt.cut), func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, 3)
			appendAlternating(t, db, 7)
			option.MustZero(db.Close())
			typeDir := filepath.Join(dir, "events", "a")
			option.MustZero(os.Rename(filepath.Join(typeDir, "0_5.bin"), filepath.Join(typeDir, "0_.bin")))

			db = openStore(t, dir, 3)
			checkMessages(t, db, dir, 7, 0)
			option.MustZero(db.DeleteThrough("a", msgstore.Seq(tt.cut)))
			checkMessages(t, db, dir, 7, tt.cut)
			if got := segmentNames(t, dir, "a"); !slices.Equal(got, tt.segments) {
				t.Errorf("segments: %v, want %v", got, tt.segments)
			}
		})
	}
}

// TestDeleteThroughErasesUnreadableBytes deletes next to a corrupt message.
func TestDeleteThroughErasesUnreadableBytes(t *testing.T) {
	tests := []struct {
		name    string
		corrupt int // index of the message of a, whose payload is changed
		erased  bool
	}{
		{"first", 0, true},
		{"between deleted ones", 1, true},
		{"before the first remaining one", 2, true},
		{"behind a remaining one", 4, false},
	}

	for _, tt := range tests {
		for _, maxMsg := range []int64{0, 64} {
			t.Run(fmt.Sprintf("%s, message size %d", tt.name, maxMsg), func(t *testing.T) {
				dir := t.TempDir()
				db := openStore(t, dir, 0)
				appendMessages(t, db, "a", 6)
				option.MustZero(db.Close())
				corrupt(t, dir, "a", payloadOf("a", tt.corrupt))

				db = option.Must(msgstore.Open(dir, msgstore.Options{Compress: msgstore.NoCompression, MaxMessageSize: maxMsg}))
				t.Cleanup(func() { _ = db.Close() })
				before := seqs(db)
				option.MustZero(db.DeleteThrough("a", 3))
				before = slices.DeleteFunc(before, func(seq uint64) bool { return seq <= 3 })
				if got := seqs(db); !slices.Equal(got, before) {
					t.Errorf("messages: %v, want %v", got, before)
				}

				rest := payloadOf("a", tt.corrupt)[1:] // without the changed byte
				data := option.Must(os.ReadFile(pendingSegments(t, dir, "a")[0]))
				if got := !bytes.Contains(data, rest); got != tt.erased {
					t.Errorf("payload of the corrupt message erased: %v, want %v", got, tt.erased)
				}

				option.MustZero(db.Close())
				db = openStore(t, dir, 0)
				if got := seqs(db); !slices.Equal(got, before) {
					t.Errorf("messages after a reopen: %v, want %v", got, before)
				}
			})
		}
	}
}

// TestDeleteThroughReportsWhatIsLeft keeps one file from being removed or read. The rest is done, and another call
// without the obstacle finishes.
func TestDeleteThroughReportsWhatIsLeft(t *testing.T) {
	tests := []struct {
		name     string
		cut      uint64
		obstacle func(t *testing.T, typeDir string) (remove func())
		left     []uint64 // of a, with the obstacle
	}{
		{"a file can not be removed", 8, func(t *testing.T, typeDir string) func() {
			if os.Geteuid() == 0 {
				t.Skip("root may remove every file")
			}

			option.MustZero(os.Chmod(typeDir, 0555))
			return func() { option.MustZero(os.Chmod(typeDir, 0755)) }
		}, []uint64{1, 3, 5, 9, 11, 13, 15, 17, 19}},
		{"a file can not be read", 8, func(t *testing.T, typeDir string) func() {
			path := filepath.Join(typeDir, "6_11.bin")
			option.MustZero(os.Rename(path, path+".away"))
			option.MustZero(os.Symlink(filepath.Base(path), path))
			return func() {
				option.MustZero(os.Remove(path))
				option.MustZero(os.Rename(path+".away", path))
			}
		}, []uint64{13, 15, 17, 19}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, 3)
			appendAlternating(t, db, 10)
			option.MustZero(db.Close())
			db = openStore(t, dir, 3) // without handles of the segments

			remove := tt.obstacle(t, filepath.Join(dir, "events", "a"))
			err := db.DeleteThrough("a", msgstore.Seq(tt.cut))
			got := seqs(db, "a")
			remove()
			if err == nil {
				t.Error("no error")
			}

			if !slices.Equal(got, tt.left) {
				t.Errorf("messages with the obstacle: %v, want %v", got, tt.left)
			}

			option.MustZero(db.DeleteThrough("a", msgstore.Seq(tt.cut)))
			checkMessages(t, db, dir, 10, tt.cut)
		})
	}
}

// TestDeleteThroughAfterACrash builds every state a crash can leave, also the ones with a torn write: the deletion
// writes the floor, removes whole segments and overwrites one from its beginning to its end.
func TestDeleteThroughAfterACrash(t *testing.T) {
	const n = 5 // a has 1, 3, 5, 7, 9 and b has 2, 4, 6, 8, 10
	for _, tt := range []struct {
		perSegment uint64
		cut        uint64
	}{{2, 1}, {2, 3}, {2, 5}, {2, 9}, {0, 5}, {0, 9}} {
		t.Run(fmt.Sprintf("%d per segment through %d", tt.perSegment, tt.cut), func(t *testing.T) {
			dir := t.TempDir()
			db := openStore(t, dir, tt.perSegment)
			appendAlternating(t, db, n)
			option.MustZero(db.Close())
			before := readTree(t, dir)

			db = openStore(t, dir, tt.perSegment)
			option.MustZero(db.DeleteThrough("a", msgstore.Seq(tt.cut)))
			option.MustZero(db.Close())
			after := readTree(t, dir)

			// the states in their order
			state := maps.Clone(before)
			var states []map[string][]byte
			add := func(name string, data []byte) {
				if data == nil {
					delete(state, name)
				} else {
					state[name] = data
				}

				states = append(states, maps.Clone(state))
			}

			floor := after["seqfloor"]
			add("seqfloor.tmp", floor[:len(floor)/2])
			add("seqfloor.tmp", nil)
			add("seqfloor", floor)
			for _, name := range slices.Sorted(maps.Keys(before)) {
				if _, ok := after[name]; !ok {
					add(name, nil)
				}
			}

			for name, data := range after {
				old, ok := before[name]
				if !ok || bytes.Equal(old, data) {
					continue
				}

				for i := range data {
					if old[i] != data[i] {
						add(name, slices.Concat(data[:i+1], old[i+1:]))
					}
				}
			}

			if len(states) < 4 {
				t.Fatalf("only %d states", len(states))
			}

			for i, files := range states {
				crashed := filepath.Join(t.TempDir(), "store")
				writeTree(t, crashed, files)
				db := openStore(t, crashed, tt.perSegment)

				var rest []uint64
				for typ, msg := range db.Replay(nil, 1, math.MaxUint64) {
					if want := payloadOf(typ, int(msg.Seq-1)/2); !bytes.Equal(msg.Payload, want) {
						t.Errorf("state %d: message %d is %q, want %q", i, msg.Seq, msg.Payload, want)
					}

					if typ == "b" || uint64(msg.Seq) > tt.cut {
						rest = append(rest, uint64(msg.Seq))
					}
				}

				if got := appendMessages(t, db, "c", 1); got[0] != 2*n+1 {
					t.Errorf("state %d: next number %d, want %d", i, got[0], 2*n+1)
				}

				option.MustZero(db.DeleteThrough("a", msgstore.Seq(tt.cut)))
				checkMessages(t, db, crashed, n, tt.cut)
				if got := seqs(db, "a", "b"); !slices.Equal(got, rest) {
					t.Errorf("state %d: messages after the second call %v, before %v", i, got, rest)
				}

				option.MustZero(db.Close())
				db = openStore(t, crashed, tt.perSegment)
				checkMessages(t, db, crashed, n, tt.cut)
				option.MustZero(db.Close())
				if t.Failed() {
					t.Fatalf("state %d of %d", i, len(states))
				}
			}
		})
	}
}

func TestDeleteThroughOfARetainedValue(t *testing.T) {
	dir := t.TempDir()
	db := openStore(t, dir, 0)
	for i := range 3 {
		option.Must(db.Put("r", msgstore.TraceID{}, payloadOf("r", i)))
	}

	option.MustZero(db.DeleteThrough("r", 2))
	if got := lastSeq(t, db, "r"); got != 3 {
		t.Errorf("value after deleting the ones before: %d, want 3", got)
	}

	option.MustZero(db.DeleteThrough("r", 3))
	if got := lastSeq(t, db, "r"); got != 0 {
		t.Errorf("value after its deletion: %d, want none", got)
	}

	option.Must(db.Put("r", msgstore.TraceID{}, payloadOf("r", 3)))
	option.MustZero(db.Close())
	db = openStore(t, dir, 0)
	if got := lastSeq(t, db, "r"); got != 4 {
		t.Errorf("next value after a reopen: %d, want 4", got)
	}
}

func TestSnapshot_ExcludesDeleteThrough(t *testing.T) {
	dir := t.TempDir()
	db := openStore(t, dir, 3)
	appendAlternating(t, db, 10)
	dst := filepath.Join(t.TempDir(), "copy")
	deleted := make(chan error, 1)
	snapshotInto(t, db, dst, func() {
		go func() { deleted <- db.DeleteThrough("a", 8) }()
	})

	option.MustZero(<-deleted)
	checkMessages(t, db, dir, 10, 8)
	checkMessages(t, openStore(t, dst, 3), dst, 10, 0)
}

// TestDeleteThroughNextToEverything deletes while two types are written and split, and a pool of few handles opens the
// files again and again.
func TestDeleteThroughNextToEverything(t *testing.T) {
	const perWriter, keep = 1500, 25
	dir := t.TempDir()
	pool := msgstore.NewFilePool(3)
	defer pool.Close()
	opts := msgstore.Options{
		Compress:    msgstore.NoCompression,
		ShouldSplit: msgstore.SplitByCount(7),
		FilePool:    pool,
	}
	db := option.Must(msgstore.Open(dir, opts))
	defer func() { _ = db.Close() }()

	var mu sync.Mutex
	written := map[msgstore.TypeID][]uint64{}
	snapshot := func(typ msgstore.TypeID) []uint64 {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(written[typ])
	}

	var writers, others sync.WaitGroup
	var done atomic.Bool
	for _, typ := range []msgstore.TypeID{"a", "b"} {
		writers.Go(func() {
			for i := range perWriter {
				seq, err := db.Append(typ, msgstore.TraceID{}, payloadOf(typ, i))
				if err != nil {
					t.Errorf("append: %v", err)
					return
				}

				mu.Lock()
				written[typ] = append(written[typ], uint64(seq))
				mu.Unlock()
			}
		})
	}

	var cut atomic.Uint64 // of a, raised before the deletion
	others.Go(func() {
		for i := 0; !done.Load(); i++ {
			a := snapshot("a")
			if len(a) <= keep {
				continue
			}

			through := a[len(a)-keep]
			cut.Store(through)
			if err := db.DeleteThrough("a", msgstore.Seq(through)); err != nil {
				t.Errorf("delete: %v", err)
				return
			}

			if i%10 == 0 {
				if err := db.AdvanceSeq(db.CommittedSeq() + 5); err != nil {
					t.Errorf("advance: %v", err)
					return
				}
			}
		}
	})

	var replays atomic.Int64
	for range 2 {
		others.Go(func() {
			for !done.Load() {
				var required []uint64
				a, b := snapshot("a"), snapshot("b")
				got := map[uint64]bool{}
				var last msgstore.Seq
				for typ, msg := range db.Replay(nil, 1, math.MaxUint64) {
					if msg.Seq <= last {
						t.Errorf("replay: %d after %d", msg.Seq, last)
						return
					}

					if !bytes.HasPrefix(msg.Payload, []byte("<payload "+string(typ)+" ")) {
						t.Errorf("replay: message %d of %s is %q", msg.Seq, typ, msg.Payload)
						return
					}

					last = msg.Seq
					got[uint64(msg.Seq)] = true
				}

				through := cut.Load()
				required = append(required, b...)
				for _, seq := range a {
					if seq > through {
						required = append(required, seq)
					}
				}

				for _, seq := range required {
					if !got[seq] {
						t.Errorf("replay: message %d is missing, deleted through %d", seq, through)
						return
					}
				}

				replays.Add(1)
			}
		})
	}

	others.Go(func() {
		var last uint64
		for !done.Load() {
			opt, err := db.Get("a")
			if err != nil {
				t.Errorf("get: %v", err)
				return
			}

			if opt.IsNone() {
				continue
			}

			msg := opt.Unwrap()
			if uint64(msg.Seq) < last || !bytes.HasPrefix(msg.Payload, []byte("<payload a ")) {
				t.Errorf("get: message %d %q after %d", msg.Seq, msg.Payload, last)
				return
			}

			last = uint64(msg.Seq)
		}
	})

	writers.Wait()
	done.Store(true)
	others.Wait()
	if replays.Load() == 0 {
		t.Error("no replay has finished meanwhile")
	}

	check := func(db *msgstore.DB) {
		t.Helper()
		through := cut.Load()
		option.MustZero(db.DeleteThrough("a", msgstore.Seq(through)))
		want := slices.DeleteFunc(snapshot("a"), func(seq uint64) bool { return seq <= through })
		if got := seqs(db, "a"); !slices.Equal(got, want) {
			t.Errorf("messages of a: %v, want %v", got, want)
		}

		if got, want := seqs(db, "b"), snapshot("b"); !slices.Equal(got, want) {
			t.Errorf("messages of b: %d, want %d", len(got), len(want))
		}

		// no segment is back, neither from the pool nor from a write behind its removal
		for _, name := range segmentNames(t, dir, "a") {
			var first, last uint64
			if strings.HasSuffix(name, "_.bin") {
				continue
			}

			option.Must(fmt.Sscanf(name, "%d_%d.bin", &first, &last))
			if last <= through {
				t.Errorf("segment %s is left after deleting through %d", name, through)
			}
		}
	}

	check(db)
	option.MustZero(db.Close())
	db = option.Must(msgstore.Open(dir, opts))
	check(db)
}
