// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package rebac

import (
	"github.com/tidwall/btree"
)

// index holds the triples twice: the forward tree sorted by source, relation and target, the backward tree sorted by
// target, relation and source. A published index is never changed, thus its trees have no locks.
type index struct {
	forward  *btree.BTreeG[fixedBinaryTriple]
	backward *btree.BTreeG[fixedBinaryTriple]
}

// indexDegree is the degree of the b-trees. The first change of a node after a publication copies it, thus smaller
// nodes copy less. The benchmarks of BenchmarkWrite with reads in between and of BenchmarkResolve show 16 as the best
// compromise: 8 slows down the reads, 32 and 64 copy 40 % respectively 190 % more bytes per write.
const indexDegree = 16

func newIndex() index {
	opts := btree.Options{NoLocks: true, Degree: indexDegree}
	return index{
		forward:  btree.NewBTreeGOptions(lessFixedBinaryTriple, opts),
		backward: btree.NewBTreeGOptions(lessFixedBinaryTriple, opts),
	}
}

func (idx *index) has(b binaryTriple) bool {
	_, ok := idx.forward.Get(b.Binary())
	return ok
}

func (idx *index) set(b binaryTriple) {
	idx.forward.Set(b.Binary())
	idx.backward.Set(b.reverse().Binary())
}

func (idx *index) delete(b binaryTriple) {
	idx.forward.Delete(b.Binary())
	idx.backward.Delete(b.reverse().Binary())
}

// read returns the latest snapshot of the index for reading without any lock. It sees every write, which has
// completed before. Changes, which have not been published yet, are published first: this is the only case, in
// which a reader briefly locks, and it never waits for a writer's I/O.
func (db *DB) read() *index {
	if db.dirty.Load() {
		db.publish()
	}

	return db.published.Load()
}

// publish makes the working index visible to the readers. Copy is O(1): both trees share all nodes afterward, and
// the working index copies a node on its first change, see [btree.BTreeG.Copy]. The published trees are never
// changed.
func (db *DB) publish() {
	db.indexMutex.Lock()
	defer db.indexMutex.Unlock()

	if !db.dirty.Load() {
		return
	}

	db.published.Store(&index{forward: db.working.forward.Copy(), backward: db.working.backward.Copy()})
	db.dirty.Store(false)
}

// workingHas tells, if the working index holds the triple. Only writers use it, while they hold the writeMutex.
func (db *DB) workingHas(b binaryTriple) bool {
	db.indexMutex.Lock()
	defer db.indexMutex.Unlock()

	return db.working.has(b)
}

// pointer is like lookup, but the empty string always has the pointer 0.
func (ix *strIndex) pointer(s string) (uint32, bool) {
	if s == "" {
		return 0, true
	}

	return ix.lookup(s)
}
