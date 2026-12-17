// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package rebac

import (
	"bytes"
	"context"
	"fmt"
	"iter"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/std/concurrent"
)

const debug = false

// DB is the ReBAC database. Reading never locks and never waits for a writer: readers use an immutable snapshot of
// the index, see [DB.read]. Writers are serialized and change a private working index, which shares its nodes with
// the published snapshot and copies them on the first change after a publication. Publishing is an O(1)
// copy-on-write snapshot, which only a reader triggers and only if something has been written since the last
// publication. Thus, a lot of writes without reads in between copy every node at most once, and reads without writes
// in between copy nothing.
type DB struct {
	store blob.Store

	// published is the latest snapshot of the index, which readers use without any lock.
	published atomic.Pointer[index]
	// dirty tells, that the working index has changes, which have not been published yet.
	dirty atomic.Bool
	// indexMutex guards the working index and the publication. It is held only for in-memory work, never while the
	// blob store is accessed, so that a reader, which publishes, never waits for I/O.
	indexMutex sync.Mutex
	// working is the index, which the writers change.
	working index
	// writeMutex serializes the writers including their access to the blob store, so that checking for a triple
	// and changing the blob store and the index happen atomically.
	writeMutex sync.Mutex

	strTable            *strTable
	mutex               sync.RWMutex
	rules               atomic.Pointer[[]bRule] // copy on write, see AddRule
	resources           concurrent.RWMap[Namespace, Resources]
	staticRules         map[bNamespace][]bStaticRelationRule // unclear, if and which performance optimizations we need. Currently, we expect a single digit number of rules.
	validateStaticRules atomic.Bool
}

// NewDB creates a new RBAC database backed by the given blob store.
// It encodes triples as strings using : as separator and uses multiple in-memory b-trees to efficiently lookup triples
// by source or by target. It avoids any further allocations by interning and re-using strings.
func NewDB(store blob.Store) (*DB, error) {
	db := &DB{
		strTable: newStrTable(),
		working:  newIndex(),
		store:    store,

		staticRules: make(map[bNamespace][]bStaticRelationRule),
	}

	db.rules.Store(new([]bRule))
	db.validateStaticRules.Store(true)

	slog.Info("loading ReBAC database from blob store...")
	count := 0
	for key, err := range store.List(context.Background(), blob.ListOptions{}) {
		if err != nil {
			return nil, err
		}

		triple, err := DecodeKey(key)
		if err != nil {
			return nil, err
		}

		db.working.set(db.intoBinary(triple))
		count++
	}

	db.dirty.Store(true)
	db.publish()

	slog.Info("indexing of ReBAC database completed", "entries", count)

	return db, nil
}

// Resolve decides, whether the source has the relation on the target. In contrast to [DB.Contains], which only
// knows the stored triples, Resolve allows the triple if
//   - it is stored as is, or
//   - it is stored for the wildcard target [AllInstances] of the same namespace, or
//   - a rule added by [DB.AddRule] derives it from a membership of the source.
//
// A triple with an empty component is never allowed. [DB.Relations] enumerates the same decision for all relations
// at once. The error is always nil and only kept for the callers.
func (db *DB) Resolve(triple Triple) (bool, error) {
	if triple.Relation == "" {
		return false, nil
	}

	// security note: newProbe never interns any string to avoid simple DOS attack vectors by just
	// requesting infinite numbers of checks, which otherwise would fill our string table with garbage.
	p, ok := db.newProbe(triple.Source, triple.Relation, triple.Target)
	if !ok {
		return false, nil
	}

	return db.check(db.read(), p, 0), nil
}

// Contains checks if the database has the given exact triple.
func (db *DB) Contains(tuple Triple) (bool, error) {
	// security note: tryIntoBinary never interns any string to avoid simple DOS attack vectors by just
	// requesting infinite numbers of checks, which otherwise would fill our string table with garbage.
	b, ok := db.tryIntoBinary(tuple)
	if !ok {
		return false, nil
	}

	return db.read().has(b), nil
}

// Query retrieves all triples that match the given query. This does not involve any resolving. Leaving
// any namespace, instance or relation empty triggers an according range search on the index with the longest
// bound prefix, see [DB.scan]. At worst, a full table scan is performed if nothing is specified, which is
// performed internally as a fixed vector comparison and will be faster than conventional string Triple equivalence.
//
// The query iterates an immutable snapshot of the index without any lock, see [DB.read]. Thus, the caller may query
// and write the database within the loop. Writes within the loop are not visible to the loop itself.
func (db *DB) Query(query Query) iter.Seq2[Triple, error] {
	return func(yield func(Triple, error) bool) {
		pattern, ok := db.tryIntoBinary(query.triple)
		if !ok {
			// some string is not interned; therefore, the result must be the empty set
			return
		}

		idx := db.read()
		if !query.hasGroupBy() {
			db.scan(idx, pattern, func(t binaryTriple) bool {
				return yield(db.fromBinary(t), nil)
			})

			return
		}

		// group by must iterate over all to collect
		relations := make(map[bRelation]struct{})
		db.scan(idx, pattern, func(t binaryTriple) bool {
			relations[t.Relation] = struct{}{}
			return true
		})

		for relation := range relations {
			if !yield(db.fromBinary(binaryTriple{Relation: relation}), nil) {
				return
			}
		}
	}
}

// plan picks the index for the pattern: the one with the longest bound prefix visits the fewest triples. It
// returns the pivot to start at, the length of the prefix every match must share and whether the backward index
// has been chosen, in which case the items are stored reversed.
func plan(pattern binaryTriple) (pivot fixedBinaryTriple, prefix int, reverse bool) {
	forward := pattern.Binary()
	backward := pattern.reverse().Binary()

	if n, m := forward.boundPrefix(), backward.boundPrefix(); m > n {
		return backward, m, true
	} else {
		return forward, n, false
	}
}

// scan yields all stored triples, which match the pattern, where a zero component matches anything. This is the
// binary core of [DB.Query]: no string is touched. The order of the yielded triples depends on the chosen index.
func (db *DB) scan(idx *index, pattern binaryTriple, yield func(binaryTriple) bool) {
	pivot, prefix, reverse := plan(pattern)
	tree := idx.forward
	if reverse {
		tree = idx.backward
	}

	if debug {
		slog.Info("db optimizer picked index", "reverse", reverse, "prefix", prefix)
	}

	tree.Ascend(pivot, func(item fixedBinaryTriple) bool {
		// exit early if the prefix does not match anymore
		if !bytes.Equal(item[:prefix], pivot[:prefix]) {
			return false
		}

		t := item.Unwrap()
		if reverse {
			t = t.reverse()
		}

		// the pattern is not just a prefix but may contain arbitrary query holes
		if !t.matches(pattern) {
			return true
		}

		return yield(t)
	})
}

// Delete removes the exact indexed tuple.
func (db *DB) Delete(tuple Triple) error {
	bTriple, ok := db.tryIntoBinary(tuple)
	if !ok {
		// not indexed
		return nil
	}

	db.writeMutex.Lock()
	defer db.writeMutex.Unlock()

	return db.deleteLocked(tuple, bTriple)
}

// deleteLocked removes the triple from the blob store and from the working index. The caller must hold the
// writeMutex.
func (db *DB) deleteLocked(tuple Triple, bTriple binaryTriple) error {
	// do not issue blind deletes which may accumulate in current persistent storage in WAL
	if !db.workingHas(bTriple) {
		return nil
	}

	if err := db.store.Delete(context.Background(), encode(tuple)); err != nil {
		return err
	}

	db.indexMutex.Lock()
	db.working.delete(bTriple)
	db.dirty.Store(true)
	db.indexMutex.Unlock()

	return nil
}

// DeleteByQuery deletes all tuples that matches the given query. See also [DB.Query] for the query rules. The
// deletion is atomic for other writers, but not for readers, which may see a part of the deletions.
func (db *DB) DeleteByQuery(query Query) error {
	pattern, ok := db.tryIntoBinary(query.triple)
	if !ok {
		// some string is not interned; therefore, nothing matches
		return nil
	}

	db.writeMutex.Lock()
	defer db.writeMutex.Unlock()

	// the snapshot is immutable, thus the working index can be changed while it is scanned
	var err error
	db.scan(db.read(), pattern, func(t binaryTriple) bool {
		err = db.deleteLocked(db.fromBinary(t), t)
		return err == nil
	})

	return err
}

// Put just inserts the given tuple in an idempotent fashion.
func (db *DB) Put(tuple Triple) error {
	b := db.intoBinary(tuple)

	if !db.HasStaticRule(StaticRule{
		Source:   tuple.Source.Namespace,
		Relation: tuple.Relation,
		Target:   tuple.Target.Namespace,
	}) {
		return fmt.Errorf("cannot insert triple: no such rule: %s:%s:%s", tuple.Source.Namespace, tuple.Relation, tuple.Target.Namespace)
	}

	db.writeMutex.Lock()
	defer db.writeMutex.Unlock()

	return db.putLocked(tuple, b)
}

// putLocked stores the triple in the blob store and in the working index. The caller must hold the writeMutex.
func (db *DB) putLocked(tuple Triple, b binaryTriple) error {
	// do not issue blind inserts which may accumulate in current persistent storage
	if db.workingHas(b) {
		return nil
	}

	if err := blob.Put(db.store, encode(tuple), nil); err != nil {
		return err
	}

	db.indexMutex.Lock()
	db.working.set(b)
	db.dirty.Store(true)
	db.indexMutex.Unlock()

	return nil
}

// PutAll always reflects the persistent state of tuples. If Put returns an error an undefined amount
// of Tuples may have been applied and persisted. All given tuples are applied in a batch which is more
// efficient than applying them one by one.
func (db *DB) PutAll(it iter.Seq2[Triple, error]) error {
	db.writeMutex.Lock()
	defer db.writeMutex.Unlock()

	for tuple, err := range it {
		if err != nil {
			return err
		}

		b := db.intoBinary(tuple)

		if !db.HasStaticRule(StaticRule{
			Source:   tuple.Source.Namespace,
			Relation: tuple.Relation,
			Target:   tuple.Target.Namespace,
		}) {
			return fmt.Errorf("cannot insert triple: no such rule: %s:%s:%s", tuple.Source.Namespace, tuple.Relation, tuple.Target.Namespace)
		}

		if err := db.putLocked(tuple, b); err != nil {
			return err
		}
	}

	return nil
}

// Count estimates the number of triples in the database.
func (db *DB) Count() (int64, error) {
	return int64(db.read().forward.Len()), nil
}

// All yields every stored triple in the order of the forward index. Like [DB.Query], it iterates an immutable
// snapshot, so that the caller may query and write the database within the loop.
func (db *DB) All() iter.Seq2[Triple, error] {
	return func(yield func(Triple, error) bool) {
		db.read().forward.Scan(func(item fixedBinaryTriple) bool {
			return yield(db.fromBinary(item.Unwrap()), nil)
		})
	}
}

// intoBinary interns any given string and encodes the triple into a fixed binary vector representation.
// Empty strings will be encoded as non-interned 0 pointers.
func (db *DB) intoBinary(t Triple) binaryTriple {
	var b binaryTriple

	srcNsID := db.strTable.Intern(string(t.Source.Namespace))
	srcInstID := db.strTable.Intern(string(t.Source.Instance))
	relID := db.strTable.Intern(string(t.Relation))
	tgtNsID := db.strTable.Intern(string(t.Target.Namespace))
	tgtInstID := db.strTable.Intern(string(t.Target.Instance))

	b.A.Namespace = bNamespace(srcNsID)
	b.A.Instance = bInstance(srcInstID)
	b.Relation = bRelation(relID)
	b.B.Namespace = bNamespace(tgtNsID)
	b.B.Instance = bInstance(tgtInstID)

	return b
}

// tryIntoBinary does not mutate the string table to avoid DOS attacks. It returns false if the triple contains
// any unknown string. Empty strings will be encoded as non-interned 0 pointers.
func (db *DB) tryIntoBinary(t Triple) (binaryTriple, bool) {
	var b binaryTriple

	ix := db.strTable.snapshot()
	srcNsID, ok := ix.pointer(string(t.Source.Namespace))
	if !ok {
		return b, false
	}
	srcInstID, ok := ix.pointer(string(t.Source.Instance))
	if !ok {
		return b, false
	}
	relID, ok := ix.pointer(string(t.Relation))
	if !ok {
		return b, false
	}
	tgtNsID, ok := ix.pointer(string(t.Target.Namespace))
	if !ok {
		return b, false
	}
	tgtInstID, ok := ix.pointer(string(t.Target.Instance))
	if !ok {
		return b, false
	}

	b.A.Namespace = bNamespace(srcNsID)
	b.A.Instance = bInstance(srcInstID)
	b.Relation = bRelation(relID)
	b.B.Namespace = bNamespace(tgtNsID)
	b.B.Instance = bInstance(tgtInstID)

	return b, true
}

// fromBinary converts the interned ids back into strings without any lock.
func (db *DB) fromBinary(b binaryTriple) Triple {
	chunks := db.strTable.strings()

	return Triple{
		Source: Entity{
			Namespace: Namespace(stringOf(chunks, uint32(b.A.Namespace))),
			Instance:  Instance(stringOf(chunks, uint32(b.A.Instance))),
		},
		Relation: Relation(stringOf(chunks, uint32(b.Relation))),
		Target: Entity{
			Namespace: Namespace(stringOf(chunks, uint32(b.B.Namespace))),
			Instance:  Instance(stringOf(chunks, uint32(b.B.Instance))),
		},
	}
}

// encode takes the triple and encodes it into a string key using a : as a separator.
// Note that : is allowed in all strings, but the nago framework itself does not use it and we
// expect it to be very uncommon in our identifiers. So there is a fast path, which checks
// if escaping is required, otherwise all strings are just concated together in a pre-allocated string builder.
func encode(tuple Triple) string {
	srcNs := string(tuple.Source.Namespace)
	srcInst := string(tuple.Source.Instance)
	rel := string(tuple.Relation)
	tgtNs := string(tuple.Target.Namespace)
	tgtInst := string(tuple.Target.Instance)

	// fast path: no escaping required
	if strings.IndexByte(srcNs, ':') == -1 &&
		strings.IndexByte(srcInst, ':') == -1 &&
		strings.IndexByte(rel, ':') == -1 &&
		strings.IndexByte(tgtNs, ':') == -1 &&
		strings.IndexByte(tgtInst, ':') == -1 {
		var sb strings.Builder
		sb.Grow(tuple.size())
		sb.WriteString(srcNs)
		sb.WriteByte(':')
		sb.WriteString(srcInst)
		sb.WriteByte(':')
		sb.WriteString(rel)
		sb.WriteByte(':')
		sb.WriteString(tgtNs)
		sb.WriteByte(':')
		sb.WriteString(tgtInst)
		return sb.String()
	}

	// slow path: escape : as ::
	escape := func(s string) string {
		return strings.ReplaceAll(s, ":", "::")
	}

	var sb strings.Builder
	sb.Grow(tuple.size() * 2) // worst case: all colons doubled
	sb.WriteString(escape(srcNs))
	sb.WriteByte(':')
	sb.WriteString(escape(srcInst))
	sb.WriteByte(':')
	sb.WriteString(escape(rel))
	sb.WriteByte(':')
	sb.WriteString(escape(tgtNs))
	sb.WriteByte(':')
	sb.WriteString(escape(tgtInst))
	return sb.String()
}

// DecodeKey takes a string key and decodes it back into a Triple.
// It uses a fast path when the key contains exactly 5 parts separated by single colons.
// If the key contains escaped colons (::), it uses a slow path to unescape them.
func DecodeKey(key string) (Triple, error) {
	// fast path: try simple split first
	parts := strings.Split(key, ":")
	if len(parts) == 5 {
		return Triple{
			Source: Entity{
				Namespace: Namespace(parts[0]),
				Instance:  Instance(parts[1]),
			},
			Relation: Relation(parts[2]),
			Target: Entity{
				Namespace: Namespace(parts[3]),
				Instance:  Instance(parts[4]),
			},
		}, nil
	}

	// slow path: handle escaped colons (::)
	// Replace :: with a placeholder, split on :, then restore : in each field.
	const placeholder = "\x00"
	unescaped := strings.ReplaceAll(key, "::", placeholder)
	fields := strings.Split(unescaped, ":")
	for i, f := range fields {
		fields[i] = strings.ReplaceAll(f, placeholder, ":")
	}

	if len(fields) != 5 {
		return Triple{}, fmt.Errorf("invalid triple key: expected 5 fields, got %d: %s", len(fields), key)
	}

	return Triple{
		Source: Entity{
			Namespace: Namespace(fields[0]),
			Instance:  Instance(fields[1]),
		},
		Relation: Relation(fields[2]),
		Target: Entity{
			Namespace: Namespace(fields[3]),
			Instance:  Instance(fields[4]),
		},
	}, nil
}

func (db *DB) RegisterResources(res Resources) bool {
	db.mutex.Lock()
	defer db.mutex.Unlock()

	if _, ok := db.resources.Get(res.Identity()); ok {
		return false
	}

	if res.Identity() == "" {
		return false
	}

	db.resources.Put(res.Identity(), res)
	return true
}

func (db *DB) UnregisterResources(res Namespace) {
	db.resources.Delete(res)
}

func (db *DB) LookupResources(res Namespace) (Resources, bool) {
	return db.resources.Get(res)
}

// AllResources returns an iterator over all registered resources. The iterator is sorted by identity.
func (db *DB) AllResources() iter.Seq[Resources] {
	tmp := slices.Collect(db.resources.Values())
	slices.SortFunc(tmp, func(a, b Resources) int {
		return strings.Compare(string(a.Identity()), string(b.Identity()))
	})

	return func(yield func(Resources) bool) {
		for _, r := range tmp {
			if !yield(r) {
				return
			}
		}
	}
}

func (db *DB) intobStaticRelationRule(rule StaticRule) bStaticRelationRule {
	return bStaticRelationRule{
		Source:   bNamespace(db.strTable.Intern(string(rule.Source))),
		Relation: bRelation(db.strTable.Intern(string(rule.Relation))),
		Target:   bNamespace(db.strTable.Intern(string(rule.Target))),
	}
}

// RegisterStaticRule appends the given static relation rule.
func (db *DB) RegisterStaticRule(rule StaticRule) {
	db.mutex.Lock()
	defer db.mutex.Unlock()

	bRule := db.intobStaticRelationRule(rule)
	tmp := db.staticRules[bRule.Source]
	tmp = append(tmp, bRule)
	db.staticRules[bRule.Source] = tmp
}

// HasStaticRule returns true if the exact rule has been registered or if no rules have been registered
// at all.
func (db *DB) HasStaticRule(rule StaticRule) bool {
	if !db.validateStaticRules.Load() {
		return true
	}

	db.mutex.RLock()
	defer db.mutex.RUnlock()

	return db.hasStaticRule(rule)
}

func (db *DB) hasStaticRule(rule StaticRule) bool {
	if len(db.staticRules) == 0 {
		return true
	}

	bRule := db.intobStaticRelationRule(rule)
	rules, ok := db.staticRules[bRule.Source]
	if !ok {
		return false
	}

	for _, rule := range rules {
		if rule == bRule {
			return true
		}
	}

	return false
}

// AllStaticRules returns an iterator over the rules, which are registered when the loop starts, in an undefined
// order. The loop may use the database, even to register more rules.
func (db *DB) AllStaticRules() iter.Seq[StaticRule] {
	return func(yield func(StaticRule) bool) {
		// rules are only appended and never changed, thus the collected slices stay valid without the lock
		db.mutex.RLock()
		sources := slices.Collect(maps.Values(db.staticRules))
		db.mutex.RUnlock()

		for _, rules := range sources {
			for _, rule := range rules {
				if !yield(StaticRule{
					Source:   Namespace(db.strTable.String(uint32(rule.Source))),
					Relation: Relation(db.strTable.String(uint32(rule.Relation))),
					Target:   Namespace(db.strTable.String(uint32(rule.Target))),
				}) {
					return
				}
			}
		}
	}
}

// ValidateStaticRules enables or disables the validation of static rules. By default, validation is enabled.
func (db *DB) ValidateStaticRules(enabled bool) {
	db.validateStaticRules.Store(enabled)
}
