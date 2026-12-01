// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package rebac

import (
	"maps"
	"math"
	"sync"
	"sync/atomic"
)

const (
	// strChunkBits is the number of bits of a pointer, which select the slot within a chunk of strings.
	strChunkBits = 12
	strChunkSize = 1 << strChunkBits
	strChunkMask = strChunkSize - 1

	// strRecentLimit is the number of strings, which are kept in the small map of recent strings, before they are
	// merged into the large base map. A publication copies at most the recent map, a merge copies the base map
	// once per strRecentLimit new strings.
	strRecentLimit = 1024
)

// strTable interns strings, so that the indices only hold small fixed-size pointers. Strings are never removed.
//
// Reading never locks: the strings are kept in chunks, which never move and whose slots never change after they
// have been set, and the lookup from a string to its pointer is an immutable snapshot, which is published like the
// index of the database, see [DB.read]: only a reader publishes, and only if a string has been interned since the
// last publication, so that interning a lot of strings without reads in between copies nothing.
type strTable struct {
	// published is the latest snapshot of the lookup, which readers use without any lock.
	published atomic.Pointer[strIndex]
	// dirty tells, that strings have been interned since the last publication.
	dirty atomic.Bool
	// chunks holds the strings by pointer, see [strTable.String].
	chunks atomic.Pointer[[]*strChunk]

	// mutex guards the fields below.
	mutex sync.Mutex
	// working is the lookup, which Intern changes. Its base map is never changed, its recent map only until it has
	// been published, see recentShared.
	working strIndex
	// recentShared tells, that the recent map of working belongs to a published snapshot and must be copied before
	// the next change.
	recentShared bool
	lastIdx      uint32 // 0 is reserved as invalid pointer
}

type strChunk [strChunkSize]string

// strIndex is the lookup from a string to its pointer. The strings of the recent map are not in the base map.
type strIndex struct {
	base   map[string]uint32
	recent map[string]uint32
}

func (ix *strIndex) lookup(s string) (uint32, bool) {
	if ptr, ok := ix.recent[s]; ok {
		return ptr, true
	}

	ptr, ok := ix.base[s]
	return ptr, ok
}

func newStrTable() *strTable {
	t := &strTable{
		working: strIndex{base: map[string]uint32{}, recent: map[string]uint32{}},
	}

	t.chunks.Store(new([]*strChunk))
	t.published.Store(&strIndex{})
	return t
}

// snapshot returns the latest lookup, publishing the interned strings first, if necessary.
func (t *strTable) snapshot() *strIndex {
	if t.dirty.Load() {
		t.publish()
	}

	return t.published.Load()
}

func (t *strTable) publish() {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	if !t.dirty.Load() {
		return
	}

	t.published.Store(&strIndex{base: t.working.base, recent: t.working.recent})
	t.recentShared = true
	t.dirty.Store(false)
}

// Lookup only returns a pointer if the string is already interned. It never locks, except for publishing strings,
// which have been interned since the last read.
func (t *strTable) Lookup(s string) (uint32, bool) {
	if s == "" {
		return 0, true
	}

	return t.snapshot().lookup(s)
}

// Intern returns either an existing pointer or a new one. It is part of writing and always locks.
func (t *strTable) Intern(s string) uint32 {
	if s == "" {
		return 0
	}

	t.mutex.Lock()
	defer t.mutex.Unlock()

	if ptr, ok := t.working.lookup(s); ok {
		return ptr
	}

	t.lastIdx++
	if math.MaxUint32 == t.lastIdx {
		panic("too many strings in table")
	}

	ptr := t.lastIdx

	// the slot is set before the pointer can be seen by anybody
	t.setString(ptr, s)

	if t.recentShared {
		t.working.recent = maps.Clone(t.working.recent)
		t.recentShared = false
	}

	t.working.recent[s] = ptr
	if len(t.working.recent) > strRecentLimit {
		// the base map may be in use by published snapshots, thus it is replaced and never changed
		base := make(map[string]uint32, len(t.working.base)+len(t.working.recent))
		maps.Copy(base, t.working.base)
		maps.Copy(base, t.working.recent)
		t.working.base = base
		t.working.recent = map[string]uint32{}
	}

	t.dirty.Store(true)
	return ptr
}

// setString stores the string at its pointer. The caller must hold the mutex.
func (t *strTable) setString(ptr uint32, s string) {
	chunks := *t.chunks.Load()
	c := int(ptr >> strChunkBits)
	if c >= len(chunks) {
		// the directory is replaced, the chunks themselves never move
		grown := make([]*strChunk, c+1)
		copy(grown, chunks)
		grown[c] = new(strChunk)
		t.chunks.Store(&grown)
		chunks = grown
	}

	chunks[c][ptr&strChunkMask] = s
}

// strings returns the current chunks to look up several pointers with a single atomic load, see [stringOf].
func (t *strTable) strings() []*strChunk {
	return *t.chunks.Load()
}

// String returns the string of the pointer. It never locks.
func (t *strTable) String(ptr uint32) string {
	return stringOf(t.strings(), ptr)
}

// stringOf returns the string of the pointer. A pointer, which has been seen through a published snapshot, has
// been set before, see [strTable.Intern].
func stringOf(chunks []*strChunk, ptr uint32) string {
	if ptr == 0 {
		return ""
	}

	c := int(ptr >> strChunkBits)
	if c >= len(chunks) {
		return ""
	}

	return chunks[c][ptr&strChunkMask]
}
