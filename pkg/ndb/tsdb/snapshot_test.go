// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package tsdb

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// snapshotTo writes a snapshot of db into dir; between runs after the moment, before the first file is copied.
func snapshotTo(t *testing.T, db *DB, dir string, between func()) {
	t.Helper()
	first := true
	err := db.Snapshot(context.Background(), func(name string, size int64, r io.Reader) error {
		if first {
			first = false
			if between != nil {
				between()
			}
		}

		if strings.HasPrefix(name, ".") {
			return fmt.Errorf("snapshot of a hidden file %s", name)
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

type point struct {
	ts  int64
	val string
}

// pointsOf reads every point of the column, numbers as text.
func pointsOf(t *testing.T, c *Column) []point {
	t.Helper()
	var res []point
	var err error
	if c.Schema().Scheme == SchemeDecimal {
		err = c.ScanI64(math.MinInt64, math.MaxInt64, func(ts []int64, vals []int64) bool {
			for i := range ts {
				res = append(res, point{ts[i], fmt.Sprint(vals[i])})
			}
			return true
		})
	} else {
		err = c.ScanString(math.MinInt64, math.MaxInt64, func(ts []int64, vals []string) bool {
			for i := range ts {
				res = append(res, point{ts[i], vals[i]})
			}
			return true
		})
	}

	if err != nil {
		t.Fatal(err)
	}

	return res
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func snapshotOptions() Options {
	return Options{
		BlockPoints: 8,
		Split:       func(s ChunkStats) bool { return s.Points >= 40 },
	}
}

// TestSnapshot_ChangesAfterTheMoment: appends, which seal the open block over its continuation records, corrections,
// deletions, a compaction, a retention, a new text of an enum and a drop after the moment of a snapshot do not change
// it. The points, which only the memory held, are in it.
func TestSnapshot_ChangesAfterTheMoment(t *testing.T) {
	db, err := Open(t.TempDir(), snapshotOptions())
	must(t, err)
	defer db.Close()

	dec, err := db.Column("plant", "power", Schema{Scheme: SchemeDecimal})
	must(t, err)
	enum, err := db.Column("plant", "status", Schema{Scheme: SchemeEnum})
	must(t, err)
	str, err := db.Column("other", "notes", Schema{Scheme: SchemeString})
	must(t, err)

	for i := range int64(100) {
		must(t, dec.PutI64(i*1000, i))
		if i == 97 {
			// a continuation record behind the sealed blocks of the open chunk
			must(t, dec.Sync())
		}
	}

	// corrections and a deletion in the head
	must(t, dec.PutI64(5000, -5))
	must(t, dec.Delete(7000))
	for i, s := range []string{"on", "off", "on", "fault"} {
		must(t, enum.PutString(int64(i)*1000, s))
	}

	must(t, str.PutString(1, "first note"))

	want := map[*Column][]point{dec: pointsOf(t, dec), enum: pointsOf(t, enum), str: pointsOf(t, str)}
	if len(dec.chunks) == 0 || dec.app.savedPts == 0 || dec.app.mem.n == 0 {
		t.Fatalf("premise: finalized chunks %d, saved points %d, points in memory %d", len(dec.chunks), dec.app.savedPts, dec.app.mem.n)
	}

	dst := filepath.Join(t.TempDir(), "copy")
	snapshotTo(t, db, dst, func() {
		// seals the open block over the record
		for i := int64(100); i < 120; i++ {
			must(t, dec.PutI64(i*1000, i))
		}

		must(t, dec.PutI64(9000, -9))
		must(t, dec.Delete(11000))
		must(t, enum.PutString(4000, "maintenance"))
		// folds the head into the chunks, rewriting them, and finalizes the open chunk
		must(t, dec.Flush())
		_, err := dec.DropBefore(30000)
		must(t, err)
		must(t, db.DropBucket("other"))
	})

	restored, err := Open(dst, snapshotOptions())
	must(t, err)
	defer restored.Close()

	for c, points := range want {
		rc, ok, err := restored.LookupColumn(c.bucket, c.name)
		must(t, err)
		if !ok {
			t.Fatalf("%s/%s is missing", c.bucket, c.name)
		}

		if got := pointsOf(t, rc); !slices.Equal(got, points) {
			t.Fatalf("%s/%s:\n\t%v\nwant\n\t%v", c.bucket, c.name, got, points)
		}
	}

	if entries, _ := os.ReadDir(db.dir); slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return strings.HasPrefix(e.Name(), ".snapshot-")
	}) {
		t.Fatal("the held files of the snapshot are left")
	}
}

// TestSnapshot_ConcurrentWriters must be run with the race detector: a snapshot amid writers holds all columns at
// one moment: a point, which a writer wrote into the second column after the first, is in the snapshot only with that
// of the first.
func TestSnapshot_ConcurrentWriters(t *testing.T) {
	db, err := Open(t.TempDir(), snapshotOptions())
	must(t, err)
	defer db.Close()

	first, err := db.Column("b", "first", Schema{Scheme: SchemeDecimal})
	must(t, err)
	second, err := db.Column("b", "second", Schema{Scheme: SchemeDecimal})
	must(t, err)

	var written atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := int64(0); ; i++ {
			select {
			case <-stop:
				return
			default:
			}

			if err := first.PutI64(i, i); err != nil {
				t.Error(err)
				return
			}

			if err := second.PutI64(i, i); err != nil {
				t.Error(err)
				return
			}

			if i%97 == 0 {
				if err := first.Sync(); err != nil {
					t.Error(err)
					return
				}
			}

			written.Store(i)
		}
	})

	for written.Load() < 3000 {
	}

	dst := filepath.Join(t.TempDir(), "copy")
	snapshotTo(t, db, dst, nil)
	close(stop)
	wg.Wait()

	restored, err := Open(dst, snapshotOptions())
	must(t, err)
	defer restored.Close()

	var counts []int
	for _, name := range []string{"first", "second"} {
		c, ok, err := restored.LookupColumn("b", name)
		must(t, err)
		if !ok {
			t.Fatalf("%s is missing", name)
		}

		points := pointsOf(t, c)
		for i, p := range points {
			if p.ts != int64(i) || p.val != fmt.Sprint(i) {
				t.Fatalf("%s: point %d is %v", name, i, p)
			}
		}

		counts = append(counts, len(points))
	}

	if counts[0] < 3000 || counts[0] != counts[1] && counts[0] != counts[1]+1 {
		t.Fatalf("points of first %d, of second %d", counts[0], counts[1])
	}
}
