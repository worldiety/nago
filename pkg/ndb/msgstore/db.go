package msgstore

import (
	"container/heap"
	"encoding/binary"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rogpeppe/go-internal/lockedfile"
	"github.com/worldiety/option"
	"go.wdy.de/nago/pkg/ndb"
)

// DB is the main event store handle. Only one process may hold it open at a time.
type DB struct {
	dir  string
	opts Options

	nextSeq atomic.Uint64 // next sequence ID to assign; only ever advanced via inflight.allocate and inflight.advance

	floorMu sync.Mutex // protects floor and its file
	floor   uint64     // persisted sequence floor, see raiseSeqFloor

	// inflight tracks allocated-but-not-yet-durable sequence numbers so that
	// CommittedSeq can tell a pending write from a permanent hole.
	inflight inflightSet

	typesMu sync.RWMutex          // protects the types map
	types   map[TypeID]*typeState // per event-type state

	lockFile *lockedfile.File // exclusive cross-platform file lock
	tindex   *timeIndex
	pool     *FilePool
	ownPool  bool            // true only if pool was created by this DB (default); shared/injected pools are not closed here
	notify   *notifyRegistry // live append/put subscribers

	// snapMu is held for writing by Snapshot during the whole snapshot and for reading by DeleteType, DeleteSeq,
	// DeleteThrough and RebuildTimeIndex, which remove or overwrite files in place. It is taken before typesMu and typeState.mu, and
	// typesMu before typeState.mu.
	snapMu sync.RWMutex
}

// Compile-time proof that the engine implements the full neutral contract as
// well as each disjoint capability on its own. If a method signature drifts
// from the ndb contract, this fails to build.
var (
	_ ndb.Messages    = (*DB)(nil)
	_ ndb.History     = (*DB)(nil)
	_ ndb.Retained    = (*DB)(nil)
	_ ndb.TimeLookup  = (*DB)(nil)
	_ ndb.Pruner      = (*DB)(nil)
	_ ndb.RangePruner = (*DB)(nil)
	_ ndb.SeqAdvancer = (*DB)(nil)
	_ ndb.Notifier    = (*DB)(nil)
	_ ndb.Watermark   = (*DB)(nil)
)

// typeState tracks the pending segment for a single event type.
// All file I/O goes through db.pool – no *os.File is held here.
type typeState struct {
	mu          sync.Mutex // per-type lock for concurrent append, also held by whoever removes or overwrites files of the type
	dir         string
	seg         *segmentFile
	writeOffset int64 // current append position in the pending segment

	// lastSeq is the highest sequence ID of the messages in the pending segment. Tombstones do not count, so it is 0
	// exactly if seg.info.MessageCount is.
	lastSeq uint64

	// the last message of the type, for O(1) Get: the segment and the file offset where it starts, 0 if there is none.
	// searchLast means that the pending segment has none after a reopen, but that an earlier one may have it.
	lastMsgPath   string
	lastMsgOffset int64
	searchLast    bool

	writeBuf []byte // reusable marshal buffer, avoids per-append heap allocation

	// stale means that a deletion or a failed split has changed the files in a way this state does not describe. Nobody
	// may use it any more, see lockTypeState.
	stale bool
}

// Open opens (or creates) the event store at dir.
// The store is exclusively locked via lockedfile; a second Open on the same dir will block.
func Open(dir string, opts Options) (*DB, error) {
	// A pool supplied by the caller (Options.FilePool / DSN filepool=N) or the
	// injected shared ndb pool is owned by that caller; only a pool allocated by
	// resolve() below as a default is owned by this DB and closed on Close.
	ownPool := opts.FilePool == nil
	opts.resolve()

	eventsDir := filepath.Join(dir, "events")
	timesDir := filepath.Join(dir, "times")
	if err := os.MkdirAll(eventsDir, 0755); err != nil {
		return nil, fmt.Errorf("msgstore: create events dir: %w", err)
	}
	if err := os.MkdirAll(timesDir, 0755); err != nil {
		return nil, fmt.Errorf("msgstore: create times dir: %w", err)
	}

	// acquire exclusive cross-platform file lock
	lockPath := filepath.Join(dir, ".lock")
	lockFile, err := lockedfile.Create(lockPath)
	if err != nil {
		return nil, fmt.Errorf("msgstore: store already locked by another process: %w", err)
	}

	if err := ndb.RemoveSnapshotLeftovers(dir); err != nil {
		lockFile.Close()
		return nil, fmt.Errorf("msgstore: remove snapshot leftovers: %w", err)
	}

	pool := opts.FilePool

	db := &DB{
		dir:      dir,
		opts:     opts,
		lockFile: lockFile,
		pool:     pool,
		ownPool:  ownPool,
		tindex:   newTimeIndex(timesDir, pool),
		types:    make(map[TypeID]*typeState),
		notify:   newNotifyRegistry(),
	}

	// bootstrap: find the global max sequence ID across all event type directories
	if err := db.bootstrap(eventsDir); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

// bootstrap scans event type directories to find the next sequence ID.
func (db *DB) bootstrap(eventsDir string) error {
	entries, err := os.ReadDir(eventsDir)
	if err != nil {
		return fmt.Errorf("msgstore: read events dir: %w", err)
	}

	var globalMax uint64
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		if !ndb.ValidTypeID(e.Name()) {
			slog.Warn("msgstore: skipping invalid event type dir", "name", e.Name())
			continue
		}

		typeDir := filepath.Join(eventsDir, e.Name())
		maxSeq, err := findMaxSeqInDir(db.pool, typeDir, db.opts.MaxMessageSize)
		if err != nil {
			// a store, which does not know its highest number, would issue numbers again
			return fmt.Errorf("msgstore: find highest sequence id: %w", err)
		}
		globalMax = max(globalMax, maxSeq)
	}

	// the numbers up to the floor are not on the disk any more, if their messages have been deleted
	db.floor = db.loadSeqFloor()
	globalMax = max(globalMax, db.floor)

	db.nextSeq.Store(globalMax + 1)
	// nothing is in flight after a bootstrap, so everything ever allocated is
	// resolved: either readable on disk or permanently gone
	db.inflight.maxEnded = globalMax
	slog.Info("msgstore: bootstrap complete", "nextSeq", db.nextSeq.Load(), "seqFloor", db.floor)
	return nil
}

// isClosed reports whether Close has been called.
func (db *DB) isClosed() bool {
	db.typesMu.RLock()
	defer db.typesMu.RUnlock()
	return db.types == nil
}

// getTypeState returns (or lazily creates) the pending segment for a type.
// Uses double-checked locking: fast path with RLock, slow path with Lock.
func (db *DB) getTypeState(typeID TypeID) (*typeState, error) {
	// fast path: type already exists
	db.typesMu.RLock()
	ts, ok := db.types[typeID]
	db.typesMu.RUnlock()
	if ok {
		return ts, nil
	}

	// slow path: create new typeState under write lock
	db.typesMu.Lock()
	defer db.typesMu.Unlock()

	// double-check after acquiring write lock
	ts, ok = db.types[typeID]
	if ok {
		return ts, nil
	}

	return db.newTypeStateLocked(typeID)
}

// newTypeStateLocked creates the state of a type, which has none yet, and continues its pending segment. Caller holds
// typesMu for writing.
func (db *DB) newTypeStateLocked(typeID TypeID) (*typeState, error) {
	if db.types == nil {
		return nil, errClosed
	}

	if !ndb.ValidTypeID(string(typeID)) {
		return nil, fmt.Errorf("msgstore: invalid type id %q", string(typeID))
	}

	typeDir := filepath.Join(db.dir, "events", string(typeID))
	if err := os.MkdirAll(typeDir, 0755); err != nil {
		return nil, fmt.Errorf("msgstore: create type dir: %w", err)
	}

	// find existing pending segment or determine minSeq for new one
	segments, err := listSegments(typeDir)
	if err != nil {
		return nil, err
	}

	var minSeq uint64
	if len(segments) > 0 {
		last := segments[len(segments)-1]
		if last.isPending() {
			minSeq = last.minSeq
		} else {
			minSeq = last.maxSeq + 1
		}
	}

	seg, err := openOrCreatePending(db.pool, typeDir, minSeq, db.opts.MaxMessageSize)
	if err != nil {
		return nil, err
	}

	ts := &typeState{
		dir:         typeDir,
		seg:         seg,
		writeOffset: seg.info.ByteSize,
		searchLast:  true,
	}

	// rebuild info for existing pending segments from the messages, which are left. Taking a tombstone for the last
	// message would lose lastSeq, and the next split would leave this segment pending beside the new one.
	if seg.info.ByteSize > segHeaderSize {
		err := scanSegment(db.pool, seg.path, db.opts.MaxMessageSize, func(offset int64, msg Message) bool {
			if msg.IsTombstone() {
				return true
			}
			seg.info.MessageCount++
			if seg.info.FirstSeqID == 0 {
				seg.info.FirstSeqID = uint64(msg.Seq)
				seg.info.FirstTimestamp = msg.TimeNano
			}
			if uint64(msg.Seq) > ts.lastSeq {
				ts.lastSeq = uint64(msg.Seq)
				ts.lastMsgPath = seg.path
				ts.lastMsgOffset = offset
			}
			return true
		})
		if err != nil {
			return nil, err
		}
	}

	db.types[typeID] = ts
	return ts, nil
}

// lockTypeState returns the state of a type, creating it if necessary, with its mu held.
func (db *DB) lockTypeState(typeID TypeID) (*typeState, error) {
	for {
		ts, err := db.getTypeState(typeID)
		if err != nil {
			return nil, err
		}

		ts.mu.Lock()
		if !ts.stale {
			return ts, nil
		}

		// continue from the files as they are now
		db.unlockTypeState(typeID, ts)
	}
}

// lockStoredTypeState is like lockTypeState for a type, which has files, and returns nil for any other, so that a
// deletion does not create it.
func (db *DB) lockStoredTypeState(typeID TypeID) (*typeState, error) {
	if !ndb.ValidTypeID(string(typeID)) {
		return nil, fmt.Errorf("msgstore: invalid type id %q", string(typeID))
	}

	if _, err := os.Stat(filepath.Join(db.dir, "events", string(typeID))); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("msgstore: stat type dir: %w", err)
	}

	return db.lockTypeState(typeID)
}

// unlockTypeState releases ts.mu and forgets the state if it is stale, so that the next one, who needs it, reads it
// from the files.
func (db *DB) unlockTypeState(typeID TypeID, ts *typeState) {
	stale := ts.stale
	ts.mu.Unlock()
	if !stale {
		return
	}

	db.typesMu.Lock()
	defer db.typesMu.Unlock()
	if db.types[typeID] == ts {
		delete(db.types, typeID)
	}
}

// Append writes a new event to the store. It assigns a globally unique,
// strictly monotonic [Seq]. Returns the assigned sequence number.
//
// Concurrent appends to different event types proceed in parallel – only
// appends to the same type are serialized via the per-type mutex. The Seq is
// assigned while that mutex is held, so that within one type the order in which
// sequence numbers are handed out matches the order in which they are written.
//
// This implements [ndb.History].
func (db *DB) Append(typeID TypeID, traceID TraceID, payload []byte) (Seq, error) {
	if int64(len(payload)) > db.opts.MaxMessageSize {
		return 0, fmt.Errorf("%w: %d bytes", ErrPayloadTooLarge, len(payload))
	}

	// compress before taking the per-type lock: compression is CPU-bound and
	// must not extend a critical section that already spans a write syscall
	enc, compressed := db.opts.Compress(typeID, payload)

	// per-type lock: allocate, marshal, write, update segment info
	ts, err := db.lockTypeState(typeID)
	if err != nil {
		return 0, err
	}

	// check split condition before writing
	if ts.seg.info.MessageCount > 0 && db.opts.ShouldSplit(ts.seg.info) {
		if err := db.splitSegment(ts); err != nil {
			db.unlockTypeState(typeID, ts)
			return 0, fmt.Errorf("msgstore: split segment: %w", err)
		}
	}

	// Allocate the sequence ID while holding the per-type lock, NOT before it.
	//
	// The counter itself is global and atomic, so allocation order is a global
	// total order either way. What the lock adds is that, within one type,
	// allocation order equals write order. Allocating outside the lock would
	// let two writers on the same type take their sequence numbers in one order
	// and win the mutex in the other, appending a lower Seq behind a higher one.
	// That breaks the ascending-order assumption three separate readers rely on:
	// replayType returns early once it passes maxSeq, the k-way merge heap in
	// Replay requires every cursor to be ascending, and finalize() records
	// lastSeq as the segment's maxSeq in the file name — so a single reordering
	// makes shouldSkipSegment discard a whole segment, permanently and across
	// reopens.
	//
	// The cost is one atomic increment inside a section that already performs a
	// pwrite, which is several orders of magnitude more expensive.
	seqID := db.inflight.allocate(&db.nextSeq)

	now := time.Now().UnixNano()

	msg := Message{
		Type:            typeID,
		Seq:             Seq(seqID),
		TimeNano:        now,
		TraceID:         traceID,
		Encoding:        enc,
		UncompressedLen: uint32(len(payload)),
		Payload:         compressed,
	}

	data := MarshalInto(&msg, ts.writeBuf)
	ts.writeBuf = data // keep for reuse on next append

	// write via pool at tracked offset (pwrite semantics)
	n, err := db.pool.WriteAt(ts.seg.path, data, ts.writeOffset)
	if err != nil {
		ts.mu.Unlock()
		// the sequence number is burned: it is never reissued, and the gap it
		// leaves is permanent. Retiring it advances the watermark so followers
		// skip it instead of waiting for a write that will never come.
		db.inflight.end(seqID)
		return 0, fmt.Errorf("msgstore: write message: %w", err)
	}

	// update segment info
	ts.lastMsgPath = ts.seg.path
	ts.lastMsgOffset = ts.writeOffset
	ts.seg.info.MessageCount++
	ts.seg.info.ByteSize += int64(n)
	ts.writeOffset += int64(n)
	if ts.seg.info.FirstSeqID == 0 {
		ts.seg.info.FirstSeqID = seqID
		ts.seg.info.FirstTimestamp = now
	}
	ts.lastSeq = seqID

	ts.mu.Unlock()

	// The message is durable and therefore visible to Replay from here on.
	// Retire it from the in-flight set BEFORE notifying, so that a subscriber
	// which immediately re-drains already sees a watermark that covers it.
	db.inflight.end(seqID)

	// update time index (has its own internal mutex)
	if err := db.tindex.Append(now, seqID); err != nil {
		slog.Warn("msgstore: time index append failed", "err", err)
	}

	// notify live subscribers (non-blocking; never stalls the writer)
	db.notify.publish(Notification{Type: typeID, Seq: Seq(seqID), TimeNano: now, TraceID: traceID})

	return Seq(seqID), nil
}

// splitSegment finalizes the current pending segment, which has at least one
// message and thus a lastSeq, and opens a new one.
// The typeState is updated in-place. Caller must hold ts.mu.
func (db *DB) splitSegment(ts *typeState) error {
	if err := ts.seg.finalize(db.pool, ts.lastSeq); err != nil {
		return err
	}
	ts.lastMsgPath = ts.seg.path // still the last message, until the next one is written

	seg, err := openOrCreatePending(db.pool, ts.dir, ts.lastSeq+1, db.opts.MaxMessageSize)
	if err != nil {
		ts.stale = true // ts.seg is finalized, nobody may append to it
		return err
	}

	// update in-place – no map modification needed
	ts.seg = seg
	ts.writeOffset = seg.info.ByteSize
	ts.lastSeq = 0
	// writeBuf is kept for reuse
	return nil
}

// Replay iterates over all messages for the given event types within the
// sequence ID range [minSeq, maxSeq]. If types is empty, all types are included.
//
// Messages are yielded in strict global sequence ID order across all requested
// types (k-way merge). This guarantees correct state reconstruction even when
// multiple correlated event types (e.g. Login + Logout) are replayed together.
//
// Pending (not yet finalized) segments are always included so that the most
// recent events are never silently omitted.
//
// Every message, which was written before the replay starts and is not deleted
// meanwhile, is yielded exactly once, also if concurrent appends split segments
// or concurrent deletions remove them. A message deleted meanwhile may be
// missing.
//
// Performance: the iterator uses zero-copy deserialization internally. The
// yielded Message.Payload is a view into a reusable read buffer and is only
// valid until the next iteration step. Callers that need to keep the payload
// beyond the current step must copy it (e.g. slices.Clone(msg.Payload)).
//
// The yielded Message.Type is populated with the type the message belongs to,
// so it is consistent with the TypeID returned as the iterator's first value.
//
// This implements [ndb.History].
func (db *DB) Replay(types []TypeID, minSeq, maxSeq Seq) iter.Seq2[TypeID, Message] {
	return func(yield func(TypeID, Message) bool) {
		eventsDir := filepath.Join(db.dir, "events")
		maxMsgSize := db.opts.MaxMessageSize
		pool := db.pool

		typeDirs := db.resolveTypeDirs(eventsDir, types)

		// Build one pull-style cursor per type.
		// Each cursor chains through all segments of that type in order.
		var cursors cursorHeap
		var stops []func()
		defer func() {
			for _, s := range stops {
				s()
			}
		}()

		for _, td := range typeDirs {
			segments, err := db.listSegmentsOf(td)
			if err != nil {
				slog.Warn("msgstore: replay list segments", "type", td.id, "err", err)
				continue
			}

			seq := replayType(pool, segments, maxMsgSize, uint64(minSeq), uint64(maxSeq))
			next, stop := iter.Pull2(seq)
			stops = append(stops, stop)

			c := &replayCursor{typeID: td.id, next: next, stop: stop}
			if c.advance() {
				cursors = append(cursors, c)
			}
		}

		// k-way merge: always pop the cursor with the smallest SequenceID
		heap.Init(&cursors)
		for cursors.Len() > 0 {
			c := heap.Pop(&cursors).(*replayCursor)
			if !yield(c.typeID, c.msg) {
				return
			}
			if c.advance() {
				heap.Push(&cursors, c)
			}
		}
	}
}

type typeDir struct {
	id  TypeID
	dir string
}

// listSegmentsOf lists the segments of a type while no split renames one, which a listing of the directory could
// otherwise contain twice or not at all.
func (db *DB) listSegmentsOf(td typeDir) ([]segmentFile, error) {
	for {
		db.typesMu.RLock()
		ts, ok := db.types[td.id]
		if !ok {
			// nobody writes a type without a state, and it gets none as long as typesMu is held
			defer db.typesMu.RUnlock()
			return listSegments(td.dir)
		}
		db.typesMu.RUnlock()

		ts.mu.Lock()
		stale := ts.stale
		var segments []segmentFile
		var err error
		if !stale {
			segments, err = listSegments(td.dir)
		}
		db.unlockTypeState(td.id, ts)
		if !stale {
			return segments, err
		}
	}
}

func (db *DB) resolveTypeDirs(eventsDir string, types []TypeID) []typeDir {
	if len(types) == 0 {
		entries, err := os.ReadDir(eventsDir)
		if err != nil {
			slog.Error("msgstore: replay readdir", "err", err)
			return nil
		}
		var result []typeDir
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if !ndb.ValidTypeID(e.Name()) {
				continue
			}
			result = append(result, typeDir{TypeID(e.Name()), filepath.Join(eventsDir, e.Name())})
		}
		return result
	}

	var result []typeDir
	for _, t := range types {
		d := filepath.Join(eventsDir, string(t))
		if _, err := os.Stat(d); err == nil {
			result = append(result, typeDir{t, d})
		}
	}
	return result
}

// SeqForTime returns the smallest [Seq] with a timestamp >= tsNano.
//
// This implements [ndb.TimeLookup].
func (db *DB) SeqForTime(tsNano int64) (Seq, error) {
	s, err := db.tindex.LookupMinSeq(tsNano)
	return Seq(s), err
}

// CommittedSeq returns the highest [Seq] for which no allocation is still
// outstanding: every Seq at or below it is either durably readable via Replay
// or permanently gone (tombstoned by [DB.DeleteSeq], superseded by [DB.Put],
// removed by [DB.DeleteType] or [DB.DeleteThrough], or skipped by
// [DB.AdvanceSeq]). No future write can fill a hole at or below it.
//
// This is what lets a follower distinguish the two reasons a Seq can be missing
// from a replay. Above the watermark a gap may still be a write in progress and
// must be waited for; at or below it the gap is final and must be stepped over.
// See [inflightSet] for why the writer has to publish this rather than the
// reader infer it.
//
// This implements [ndb.Watermark].
func (db *DB) CommittedSeq() Seq {
	return Seq(db.inflight.committed())
}

// Put writes or overwrites the single retained event for the given type.
// It behaves like MQTT retained messages: only the latest value is kept,
// previous values are physically overwritten.
//
// The message is always written at offset segHeaderSize (the very first
// message slot in the pending segment). No segment splitting is performed
// and the time index is not updated, because Put-based types are intended
// for "last known value" semantics without history.
//
// The sequence ID is still allocated from the global monotonic counter so
// that consumers can detect updates via sequence comparison.
//
// No file truncation is needed when the new message is smaller than the
// previous one: the stale tail bytes start in the middle of the old frame
// and therefore cannot form a valid sync marker + CRC combination.
// readMessages / Replay will stop at the invalid boundary. On the next
// DB reopen, repairTailTruncation cleans up the stale tail once.
// Get reads directly via lastMsgOffset + TotalLen and never sees the tail.
//
// This implements [ndb.Retained].
func (db *DB) Put(typeID TypeID, traceID TraceID, payload []byte) (Seq, error) {
	if int64(len(payload)) > db.opts.MaxMessageSize {
		return 0, fmt.Errorf("%w: %d bytes", ErrPayloadTooLarge, len(payload))
	}

	// compress before taking the per-type lock (see Append)
	enc, compressed := db.opts.Compress(typeID, payload)

	// per-type lock: allocate, marshal, overwrite at fixed offset, update info
	ts, err := db.lockTypeState(typeID)
	if err != nil {
		return 0, err
	}

	// Allocate under the lock, for the same reason as Append: allocation order
	// and write order must agree within a type. Put additionally overwrites the
	// previous value, so the superseded Seq is gone for good — retiring this
	// Seq from the in-flight set is what later lets a follower step over that
	// permanent hole instead of waiting on it.
	seqID := db.inflight.allocate(&db.nextSeq)

	now := time.Now().UnixNano()

	msg := Message{
		Type:            typeID,
		Seq:             Seq(seqID),
		TimeNano:        now,
		TraceID:         traceID,
		Encoding:        enc,
		UncompressedLen: uint32(len(payload)),
		Payload:         compressed,
	}

	data := MarshalInto(&msg, ts.writeBuf)
	ts.writeBuf = data // keep for reuse

	// always write at the first message slot – overwrites the previous value
	n, err := db.pool.WriteAt(ts.seg.path, data, segHeaderSize)
	if err != nil {
		ts.mu.Unlock()
		db.inflight.end(seqID)
		return 0, fmt.Errorf("msgstore: put message: %w", err)
	}

	// update segment info – always exactly one message
	ts.seg.info.MessageCount = 1
	ts.seg.info.ByteSize = segHeaderSize + int64(n)
	ts.seg.info.FirstSeqID = seqID
	ts.seg.info.FirstTimestamp = now
	ts.writeOffset = segHeaderSize + int64(n)
	ts.lastMsgPath = ts.seg.path
	ts.lastMsgOffset = segHeaderSize
	ts.lastSeq = seqID

	ts.mu.Unlock()

	// durable and visible: retire before notifying (see Append)
	db.inflight.end(seqID)

	// deliberately no time index update – Put types have no history

	// notify live subscribers (non-blocking; never stalls the writer)
	db.notify.publish(Notification{Type: typeID, Seq: Seq(seqID), TimeNano: now, TraceID: traceID})

	return Seq(seqID), nil
}

// Get returns the last message written to the given event type.
// This works efficiently for both Put-based (retain) and Append-based
// (history) types by reading directly from the cached lastMsgOffset
// in a single ReadAt call – no segment scanning required.
//
// If the last message has been deleted, Get returns the last one that remains,
// also from an earlier segment. Only the first Get after that scans for it.
//
// Returns an empty option (with a nil error) if the type has no message. The
// returned Message.Payload is an independent copy safe to retain, and
// Message.Type is set to typeID.
//
// This implements [ndb.Retained].
func (db *DB) Get(typeID TypeID) (option.Opt[Message], error) {
	ts, err := db.lockTypeState(typeID)
	if err != nil {
		return option.None[Message](), err
	}
	defer ts.mu.Unlock()

	if ts.lastMsgOffset == 0 && ts.searchLast {
		if err := db.findLastMessage(ts); err != nil {
			return option.None[Message](), err
		}
	}

	if ts.lastMsgOffset == 0 {
		return option.None[Message](), nil
	}

	pool := db.pool
	path := ts.lastMsgPath
	maxMsgSize := db.opts.MaxMessageSize

	// read the frame header to determine the total message size
	hdr := make([]byte, prePayloadSize)
	if _, err := pool.ReadAt(path, hdr, ts.lastMsgOffset); err != nil {
		return option.None[Message](), fmt.Errorf("msgstore: get read header: %w", err)
	}

	if [8]byte(hdr[0:8]) != syncMarker {
		return option.None[Message](), fmt.Errorf("msgstore: get: %w", ErrInvalidSyncMarker)
	}

	innerLen := binary.BigEndian.Uint32(hdr[8:12])
	framedTotal := int64(msgFrameOverhead) + int64(innerLen)

	// read the complete framed message
	buf := make([]byte, framedTotal)
	if _, err := pool.ReadAt(path, buf, ts.lastMsgOffset); err != nil {
		return option.None[Message](), fmt.Errorf("msgstore: get read message: %w", err)
	}

	msg, _, err := UnmarshalMessage(buf, maxMsgSize)
	if err != nil {
		return option.None[Message](), fmt.Errorf("msgstore: get unmarshal: %w", err)
	}
	msg.Type = typeID

	return option.Some(msg), nil
}

// findLastMessage looks for the last message of a type, whose pending segment has none, from the newest segment to the
// oldest. Caller holds ts.mu.
func (db *DB) findLastMessage(ts *typeState) error {
	segments, err := listSegments(ts.dir)
	if err != nil {
		return fmt.Errorf("msgstore: list segments: %w", err)
	}

	for _, seg := range slices.Backward(segments) {
		var last Seq
		err := scanSegment(db.pool, seg.path, db.opts.MaxMessageSize, func(offset int64, msg Message) bool {
			if msg.Seq > last {
				last = msg.Seq
				ts.lastMsgPath = seg.path
				ts.lastMsgOffset = offset
			}
			return true
		})
		if err != nil {
			ts.lastMsgOffset = 0
			return err
		}
		if last > 0 {
			break
		}
	}

	ts.searchLast = false
	return nil
}

// Subscribe registers fn for messages newly written via Append or Put for the
// given types (empty = all types). fn is invoked synchronously on the writer's
// goroutine right after the message becomes durable, so it must be fast and must
// not write back into the same store (see [ndb.Notifier]).
//
// The returned close function unsubscribes and is idempotent. All subscriptions
// are also dropped by [DB.Close].
//
// This implements [ndb.Notifier]. For a convenient "replay then follow" stream,
// see [ndb.Tail].
func (db *DB) Subscribe(types []TypeID, fn func(Notification)) (close func()) {
	return db.notify.subscribe(types, fn)
}

// Close releases all resources: the file pool and the lock file.
func (db *DB) Close() error {
	// drop live subscribers first
	if db.notify != nil {
		db.notify.closeAll()
	}

	db.typesMu.Lock()
	db.types = nil
	db.typesMu.Unlock()

	var firstErr error

	// flush buffered time index entries to disk
	if db.tindex != nil {
		if err := db.tindex.Flush(); err != nil {
			firstErr = err
		}
	}

	// Only close a pool this DB owns. A shared pool injected by ndb (or a
	// caller-supplied pool) is closed by its owner, not here.
	if db.ownPool && db.pool != nil {
		if err := db.pool.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if db.lockFile != nil {
		db.lockFile.Close()
		db.lockFile = nil
	}

	return firstErr
}

// RebuildTimeIndex deletes the existing time index and rebuilds it from
// scratch by scanning all segments across all event types in global sequence
// order. Tombstoned messages are excluded from the rebuilt index.
//
// This is useful when the time index has become stale due to message
// deletions or missed index entries (e.g. after a crash).
//
// The caller must ensure that no concurrent Append calls are in progress
// during the rebuild.
func (db *DB) RebuildTimeIndex() error {
	db.snapMu.RLock()
	defer db.snapMu.RUnlock()

	// flush pending time index entries before tearing down
	if err := db.tindex.Flush(); err != nil {
		return fmt.Errorf("msgstore: flush time index before rebuild: %w", err)
	}

	// evict all time index files from the pool and remove the directory
	timesDir := filepath.Join(db.dir, "times")
	_ = filepath.WalkDir(timesDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		db.pool.Evict(path)
		return nil
	})

	if err := os.RemoveAll(timesDir); err != nil {
		return fmt.Errorf("msgstore: remove times dir: %w", err)
	}
	if err := os.MkdirAll(timesDir, 0755); err != nil {
		return fmt.Errorf("msgstore: recreate times dir: %w", err)
	}

	// replace in-memory time index with a fresh instance
	db.tindex = newTimeIndex(timesDir, db.pool)

	// iterate all messages in global sequence order and rebuild the index
	var count uint64
	for _, msg := range db.Replay(nil, 0, ^Seq(0)) {
		if err := db.tindex.Append(msg.TimeNano, uint64(msg.Seq)); err != nil {
			return fmt.Errorf("msgstore: rebuild time index append: %w", err)
		}
		count++
	}

	// flush the rebuilt index to disk
	if err := db.tindex.Flush(); err != nil {
		return fmt.Errorf("msgstore: flush rebuilt time index: %w", err)
	}

	slog.Info("msgstore: time index rebuild complete", "entries", count)
	return nil
}

// DeleteType removes all events for the given event type by deleting the
// entire type directory. The in-memory state for the type is also cleaned up.
// Time index entries are intentionally kept for performance reasons. The
// numbers of the events are not issued again, also not after a reopen.
//
// This implements [ndb.Pruner].
func (db *DB) DeleteType(typeID TypeID) error {
	if !ndb.ValidTypeID(string(typeID)) {
		return fmt.Errorf("msgstore: invalid type id %q", string(typeID)) // "" would be the directory of all types
	}

	db.snapMu.RLock()
	defer db.snapMu.RUnlock()

	for {
		db.typesMu.Lock()
		ts, ok := db.types[typeID]
		if !ok {
			// nobody writes a type without a state, and it gets none as long as typesMu is held
			defer db.typesMu.Unlock()
			return db.removeTypeDir(typeID)
		}
		db.typesMu.Unlock()

		ts.mu.Lock()
		if ts.stale {
			db.unlockTypeState(typeID, ts)
			continue
		}

		// also if it fails, since a part of the files may be gone by then
		ts.stale = true
		defer db.unlockTypeState(typeID, ts)
		return db.removeTypeDir(typeID)
	}
}

// removeTypeDir removes the directory of a type with its segments. Caller keeps everybody from writing the type.
func (db *DB) removeTypeDir(typeID TypeID) error {
	typeDir := filepath.Join(db.dir, "events", string(typeID))
	segments, err := listSegments(typeDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("msgstore: list segments: %w", err)
	}

	// any number issued so far may be the one of a message of this type
	if err := db.raiseSeqFloor(db.nextSeq.Load() - 1); err != nil {
		return err
	}

	// through the pool, so that a concurrent replay can not bring back the handle of a removed file, which would take
	// the writes to the next file of the same name
	for _, seg := range segments {
		if err := db.pool.Remove(seg.path); err != nil {
			return fmt.Errorf("msgstore: remove segment: %w", err)
		}
	}

	// remove the entire type directory
	if err := os.RemoveAll(typeDir); err != nil {
		return fmt.Errorf("msgstore: remove type dir: %w", err)
	}

	return nil
}

// DeleteSeq soft-deletes a single message by overwriting it as a tombstone.
// The Seq is set to 0 and the payload is zeroed out. The message frame
// size and time index entries are preserved for performance reasons. The number
// is not issued again, also not after a reopen.
// Returns ErrNotFound if no message with the given seq exists for the type.
//
// Appends to the type wait until the segment with the message is searched.
//
// This implements [ndb.Pruner].
func (db *DB) DeleteSeq(typeID TypeID, seq Seq) error {
	db.snapMu.RLock()
	defer db.snapMu.RUnlock()

	ts, err := db.lockStoredTypeState(typeID)
	if err != nil {
		return err
	}
	if ts == nil {
		return ErrNotFound
	}
	defer db.unlockTypeState(typeID, ts)

	segments, err := listSegments(ts.dir)
	if err != nil {
		return fmt.Errorf("msgstore: list segments: %w", err)
	}

	for _, seg := range segments {
		// skip finalized segments where seqID is outside range
		if shouldSkipSegment(seg, uint64(seq), uint64(seq)) {
			continue
		}

		found := false
		var delErr error
		err := scanSegment(db.pool, seg.path, db.opts.MaxMessageSize, func(offset int64, msg Message) bool {
			if msg.IsTombstone() || msg.Seq != seq {
				return true
			}

			found = true
			if delErr = db.raiseSeqFloor(uint64(seq)); delErr == nil {
				ts.stale = seg.path == ts.lastMsgPath && offset == ts.lastMsgOffset
				delErr = writeTombstone(db.pool, seg.path, offset, msg)
			}
			return false
		})
		if err := errors.Join(err, delErr); err != nil {
			return err
		}
		if found {
			return nil
		}
	}

	return ErrNotFound
}

// writeTombstone overwrites a message in place as a tombstone: SequenceID is set to 0, the payload is zeroed, encoding
// is set to raw, and the CRC is recomputed. The frame header with the length stays as it is, so that a concurrent
// replay, which reads a part of the old and a part of the new message, still finds the next one.
func writeTombstone(pool *FilePool, path string, offset int64, msg Message) error {
	data := MarshalBinary(&Message{
		TimeNano: msg.TimeNano,
		TraceID:  msg.TraceID,
		Encoding: EncodingRaw,
		Payload:  make([]byte, len(msg.Payload)),
	})
	if _, err := pool.WriteAt(path, data[msgFrameOverhead:], offset+msgFrameOverhead); err != nil {
		return fmt.Errorf("msgstore: write tombstone: %w", err)
	}
	return nil
}
