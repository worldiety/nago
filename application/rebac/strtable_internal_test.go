// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package rebac

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

// TestStrTableConcurrent interns more strings than fit into the recent map and into a single chunk, while other
// goroutines look up the strings, which have been interned before. Run it with -race.
func TestStrTableConcurrent(t *testing.T) {
	tbl := newStrTable()
	const n = 3*strRecentLimit + strChunkSize + 17

	// published holds the number of strings, whose interning has completed
	var published atomic.Int64
	ptrs := make([]atomic.Uint32, n)

	var readers sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}

				known := int(published.Load())
				if known == 0 {
					continue
				}

				k := i % known
				s := fmt.Sprintf("s%d", k)
				ptr, ok := tbl.Lookup(s)
				if !ok || ptr != ptrs[k].Load() {
					t.Errorf("lookup of %s: got %d %v, want %d", s, ptr, ok, ptrs[k].Load())
					return
				}

				if got := tbl.String(ptr); got != s {
					t.Errorf("string of %d: got %q, want %q", ptr, got, s)
					return
				}
			}
		}()
	}

	for i := range n {
		ptrs[i].Store(tbl.Intern(fmt.Sprintf("s%d", i)))
		published.Store(int64(i + 1))
	}

	close(stop)
	readers.Wait()

	// interning again returns the same pointers and unknown strings stay unknown
	for i := range n {
		if ptr := tbl.Intern(fmt.Sprintf("s%d", i)); ptr != ptrs[i].Load() {
			t.Fatalf("intern of s%d changed its pointer", i)
		}
	}

	if _, ok := tbl.Lookup("unknown"); ok {
		t.Fatal("an unknown string must not be found")
	}

	if ptr, ok := tbl.Lookup(""); !ok || ptr != 0 {
		t.Fatal("the empty string must have the pointer 0")
	}
}
