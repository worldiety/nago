// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/logging"
	"go.wdy.de/nago/presentation/proto"
)

// TransferEndpoint is the address, to which the frontend sends the files of a user, see
// [Application.TransferHandler].
const TransferEndpoint = "/api/nago/v1/transfer/"

const (
	// headerTransfer has the token of a selection, headerFile and headerOffset describe a part.
	headerTransfer = "X-Nago-Transfer"
	headerFile     = "X-Nago-File"
	headerOffset   = "X-Nago-Offset"

	// minTokenLen are 128 bits as hexadecimal digits.
	minTokenLen = 32

	// maxTransferRequest limits everything but the content of the files. It has space for the longest paths.
	maxTransferRequest = 1 << 20

	// maxSelections is how many selections with unfinished files a window may have at the same time.
	maxSelections = 32

	// maxWatched is how many selections a page may watch by a single request. It has more than those of its window, if
	// the window has been replaced after an interruption.
	maxWatched = 4 * maxSelections

	// maxEndedTokens is how many tokens of ended selections are remembered.
	maxEndedTokens = 10_000

	// destroyPatience is how long the receivers may need to abort, when the application ends.
	destroyPatience = 5 * time.Second
)

// transferHold is the longest time, for which a request waits for the application. It is shorter than the usual
// timeout of a proxy. Afterwards, the frontend asks again.
const transferHold = 20 * time.Second

// partSilence is, after which time without any byte a connection is considered as lost. Otherwise, an open connection
// could occupy whatever the receiver needs for its part for ever.
const partSilence = time.Minute

// transfers are all selections of an application, whose files are not transferred completely yet. They do not belong
// to their scope, which ends a minute after the connection of its window got lost.
type transfers struct {
	mutex  sync.Mutex
	tokens map[string]*selection
	closed bool

	// ended are the tokens of the latest ended selections. A request, which has been overtaken by the end of its
	// selection, must not start it again. The queue has the oldest one at next, when it is full.
	ended      map[string]struct{}
	endedQueue []string
	next       int

	// receivers are those, which are neither complete nor aborted.
	receivers sync.WaitGroup
}

func (a *transfers) find(token string) (*selection, bool) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	s, ok := a.tokens[token]
	return s, ok
}

// bury remembers, that the selection of the token has ended.
func (a *transfers) bury(token string) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	if _, ok := a.tokens[token]; !ok {
		a.buryLocked(token)
	}
}

func (a *transfers) buryLocked(token string) {
	if _, ok := a.ended[token]; ok {
		return
	}

	if a.ended == nil {
		a.ended = map[string]struct{}{}
	}

	a.ended[token] = struct{}{}
	if len(a.endedQueue) < maxEndedTokens {
		a.endedQueue = append(a.endedQueue, token)
		return
	}

	delete(a.ended, a.endedQueue[a.next])
	a.endedQueue[a.next] = token
	a.next = (a.next + 1) % maxEndedTokens
}

// put adds the selection, unless its token is already known, whose selection is returned instead.
func (a *transfers) put(s *selection) (*selection, error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	if a.closed {
		return nil, ErrTransferEnded
	}

	if _, ok := a.ended[s.token]; ok {
		return nil, ErrTransferEnded
	}

	if former, ok := a.tokens[s.token]; ok {
		return former, nil
	}

	count := 0
	var oldest *selection
	for _, other := range a.tokens {
		if other.scope == s.scope {
			count++
			if other.idle() && (oldest == nil || other.contact.Load() < oldest.contact.Load()) {
				oldest = other
			}
		}
	}

	if count >= maxSelections {
		if oldest == nil {
			return nil, errTooManyFiles
		}

		delete(a.tokens, oldest.token)
		a.buryLocked(oldest.token)
		go oldest.end(ErrTransferEnded)
	}

	if a.tokens == nil {
		a.tokens = map[string]*selection{}
	}

	a.tokens[s.token] = s
	s.receivers = &a.receivers
	s.forget = func() {
		a.mutex.Lock()
		defer a.mutex.Unlock()

		delete(a.tokens, s.token)
		a.buryLocked(s.token)
	}

	go s.watch()
	return s, nil
}

// end ends all selections, which match.
func (a *transfers) end(match func(s *selection) bool) {
	a.mutex.Lock()
	var ended []*selection
	for _, s := range a.tokens {
		if match(s) {
			ended = append(ended, s)
		}
	}
	a.mutex.Unlock()

	for _, s := range ended {
		s.end(ErrTransferEnded)
	}
}

// destroy ends all selections for ever and gives their receivers a moment to abort.
func (a *transfers) destroy() {
	a.mutex.Lock()
	a.closed = true
	a.mutex.Unlock()

	a.end(func(*selection) bool { return true })

	done := make(chan struct{})
	go func() {
		a.receivers.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(destroyPatience):
		slog.Warn("some uploads have not been aborted in time")
	}
}

// EndStaleTransfers ends the uploads, whose browser has not been seen for 30 minutes at the given time, and rejects the
// files, about which the application has not decided in time, see [ImportFilesOptions.DecideWithin]. This happens by
// itself each minute, so it is only useful for a test, which does not want to wait.
func (a *Application) EndStaleTransfers(now time.Time) {
	a.transfers.mutex.Lock()
	all := slices.Collect(maps.Values(a.transfers.tokens))
	a.transfers.mutex.Unlock()

	for _, s := range all {
		s.endStale(now)
	}
}

// ownerOf returns the current login of the session.
func (a *Application) ownerOf(id session.ID) transferOwner {
	current := a.findVirtualSession(id)
	return transferOwner{
		session:         id,
		user:            current.User().UnwrapOr(""),
		authenticatedAt: current.AuthenticatedAt().UnwrapOr(time.Time{}).UnixNano(),
	}
}

// selectRequest announces files, which the user has selected. The first request with a token starts the selection. It
// may have no files yet, so that the selection already belongs to its import, while the browser still looks for them.
type selectRequest struct {
	Scope    proto.ScopeID `json:"scope"`
	Receiver string        `json:"receiver"`
	// Revision is the one, which the user has seen, see [AcceptRevision]. Zero is the latest one.
	Revision int64           `json:"revision"`
	Files    []announcedFile `json:"files"`
}

type selectResponse struct {
	// Parallel is how many files of the selection may be sent at the same time.
	Parallel int `json:"parallel"`
}

type statusRequest struct {
	Files []string `json:"files"`
	// Wait is like that of watchRequest, which has replaced it. Only a page, which has been loaded before, still uses it.
	Wait int64 `json:"wait"`
}

type statusResponse struct {
	Files []fileStatus `json:"files"`
}

// watchRequest asks for files of several selections. A single request for all of them tells a decision of the
// application at once, no matter how many selections wait for one.
type watchRequest struct {
	Selections []watchedSelection `json:"selections"`
	// Wait is, for how many milliseconds the answer may take, until at least one file does not wait for the
	// application anymore.
	Wait int64 `json:"wait"`
}

type watchedSelection struct {
	Token string   `json:"token"`
	Files []string `json:"files"`
}

// watchResponse has the selections in the order of the request.
type watchResponse struct {
	Selections []watchedStatus `json:"selections"`
}

type watchedStatus struct {
	// Ended is the answer to an unknown selection.
	Ended bool         `json:"ended,omitempty"`
	Files []fileStatus `json:"files"`
}

// endRequest aborts the files or all of them, if there are none given. The token is within the body, because the
// browser sends no header, while it closes a page.
type endRequest struct {
	Token string   `json:"token"`
	Files []string `json:"files"`
}

// TransferHandler receives the files, which a user has selected for an import, see [Window.ImportFiles]. It has to be
// mounted at [TransferEndpoint]. The function requester returns the session of a request.
//
// A request is only answered as the session and the login, which have selected the files. All others get the answer to
// an unknown selection. A token of a selection is a secret, which is never part of an address.
func (a *Application) TransferHandler(requester func(r *http.Request) session.ID) http.Handler {
	find := func(r *http.Request, token string) (*selection, bool) {
		s, ok := a.transfers.find(token)
		if !ok {
			return nil, false
		}

		id := requester(r)
		if id != s.owner.session {
			slog.Warn("refused an upload of another session", "scope", logging.Secret(string(s.scope)))
			return nil, false
		}

		if a.ownerOf(id) != s.owner {
			s.end(ErrTransferEnded)
			return nil, false
		}

		s.touch()
		return s, true
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+TransferEndpoint+"select", func(w http.ResponseWriter, r *http.Request) {
		var req selectRequest
		token := r.Header.Get(headerTransfer)
		if !readJSON(w, r, &req) {
			return
		}

		s, ok := find(r, token)
		if !ok {
			var err error
			if s, err = a.openSelection(token, req, requester(r)); err != nil {
				refuse(w, err)
				return
			}

			// the token may be known in the meantime
			if s, ok = find(r, token); !ok {
				refuse(w, ErrTransferEnded)
				return
			}
		}

		if err := s.announce(req.Files); err != nil {
			refuse(w, err)
			return
		}

		writeJSON(w, selectResponse{Parallel: s.parallel()})
	})

	mux.HandleFunc("POST "+TransferEndpoint+"status", func(w http.ResponseWriter, r *http.Request) {
		var req statusRequest
		if !readJSON(w, r, &req) {
			return
		}

		s, ok := find(r, r.Header.Get(headerTransfer))
		if !ok {
			refuse(w, ErrTransferEnded)
			return
		}

		if len(req.Files) > maxPending {
			refuse(w, errTooManyFiles)
			return
		}

		writeJSON(w, statusResponse{Files: s.await(r.Context(), req.Files, holdOf(req.Wait), fileStatus.waiting)})
	})

	mux.HandleFunc("POST "+TransferEndpoint+"watch", func(w http.ResponseWriter, r *http.Request) {
		var req watchRequest
		if !readJSON(w, r, &req) {
			return
		}

		if len(req.Selections) > maxWatched || slices.ContainsFunc(req.Selections, func(s watchedSelection) bool { return len(s.Files) > maxPending }) {
			refuse(w, errTooManyFiles)
			return
		}

		selections := make([]*selection, len(req.Selections))
		for i, watched := range req.Selections {
			selections[i], _ = find(r, watched.Token)
		}

		// an ended selection does not wait for anything
		if hold := holdOf(req.Wait); hold > 0 && !slices.Contains(selections, nil) {
			awaitAny(r.Context(), selections, req.Selections, hold)
		}

		res := watchResponse{Selections: make([]watchedStatus, len(selections))}
		for i, s := range selections {
			if s == nil {
				res.Selections[i].Ended = true
				continue
			}

			res.Selections[i].Files = s.await(r.Context(), req.Selections[i].Files, 0, fileStatus.waiting)
		}

		writeJSON(w, res)
	})

	mux.HandleFunc("POST "+TransferEndpoint+"part", func(w http.ResponseWriter, r *http.Request) {
		s, ok := find(r, r.Header.Get(headerTransfer))
		if !ok {
			refuse(w, ErrTransferEnded)
			return
		}

		key := r.Header.Get(headerFile)
		t, ok := s.file(key)
		if !ok {
			refuse(w, ErrTransferEnded)
			return
		}

		offset, err := strconv.ParseInt(r.Header.Get(headerOffset), 10, 64)
		if err != nil {
			refuse(w, errBadPart)
			return
		}

		body := &partBody{body: r.Body, setDeadline: http.NewResponseController(w).SetReadDeadline, silence: partSilence}
		err = t.acceptPart(offset, r.ContentLength, body, body.interrupt, transferHold)
		body.done()
		if err != nil {
			refuse(w, err)
			return
		}

		// the next part or file follows at once, if the application is fast enough
		status := s.await(r.Context(), []string{key}, transferHold, func(f fileStatus) bool {
			return f.waiting() && !(f.State == transferCompleting && s.parallel() > 1)
		})
		writeJSON(w, statusResponse{Files: status})
	})

	mux.HandleFunc("POST "+TransferEndpoint+"end", func(w http.ResponseWriter, r *http.Request) {
		var req endRequest
		if !readJSON(w, r, &req) {
			return
		}

		s, ok := find(r, req.Token)
		if !ok && len(req.Files) == 0 && validToken(req.Token) {
			// it may have overtaken the first request of its selection
			a.transfers.bury(req.Token)
		}

		if ok {
			if len(req.Files) == 0 {
				s.end(ErrTransferEnded)
			}

			for _, key := range req.Files {
				if t, ok := s.file(key); ok {
					t.end(ErrTransferEnded)
				}
			}
		}

		w.WriteHeader(http.StatusNoContent)
	})

	return mux
}

// holdOf returns for how long a request may wait, which asks for the given milliseconds.
func holdOf(wait int64) time.Duration {
	return time.Duration(min(max(wait, 0), transferHold.Milliseconds())) * time.Millisecond
}

// awaitAny returns, as soon as the frontend can go on with any of the watched files, at the latest after the hold time.
func awaitAny(ctx context.Context, selections []*selection, watched []watchedSelection, hold time.Duration) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var group sync.WaitGroup
	for i, s := range selections {
		if len(watched[i].Files) == 0 {
			// this one only gives a sign of life
			continue
		}

		group.Go(func() {
			defer cancel()
			s.await(ctx, watched[i].Files, hold, fileStatus.waiting)
		})
	}

	group.Wait()
}

// partBody is the body of a request, whose reads end after a while without any byte or at once by an interrupt.
type partBody struct {
	body        io.Reader
	setDeadline func(deadline time.Time) error
	silence     time.Duration

	mutex       sync.Mutex
	interrupted bool
	answering   bool
}

func (b *partBody) Read(p []byte) (int, error) {
	b.mutex.Lock()
	if b.interrupted {
		b.mutex.Unlock()
		return 0, errPartGivenUp
	}

	// not supported by an in-process test
	_ = b.setDeadline(time.Now().Add(b.silence))
	b.mutex.Unlock()

	return b.body.Read(p)
}

func (b *partBody) interrupt() {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	// the connection serves another request later, which must not be interrupted
	if !b.answering {
		b.interrupted = true
		_ = b.setDeadline(time.Now())
	}
}

// done has to be called, when nobody reads anymore.
func (b *partBody) done() {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	b.answering = true
	if !b.interrupted {
		_ = b.setDeadline(time.Time{})
	}
}

func validToken(token string) bool {
	return len(token) >= minTokenLen && len(token) <= 4*minTokenLen
}

// openSelection starts a selection for the import of a window.
func (a *Application) openSelection(token string, req selectRequest, requester session.ID) (*selection, error) {
	if !validToken(token) {
		return nil, errBadPart
	}

	entry, ok := a.importEntry(req.Scope, req.Receiver, req.Revision, requester)
	if !ok {
		return nil, ErrTransferEnded
	}

	s := newSelection(a.ctx, token, entry)
	s.scope = req.Scope
	s.owner = entry.owner
	kept, err := a.transfers.put(s)
	if kept != s {
		s.cancel()
	}

	return kept, err
}

func refuse(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, ErrTransferEnded):
		status = http.StatusNotFound
	case errors.Is(err, errTooManyFiles):
		status = http.StatusTooManyRequests
	}

	http.Error(w, http.StatusText(status), status)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTransferRequest)).Decode(v)
	if err == nil {
		return true
	}

	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
		return false
	}

	slog.Error("cannot read the request of an upload", "err", err)
	refuse(w, errBadPart)
	return false
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		slog.Info("cannot answer an upload", "err", err)
	}
}
