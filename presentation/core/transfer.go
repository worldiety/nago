// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/application/xerror"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/xstrings"
	"go.wdy.de/nago/presentation/proto"
	"golang.org/x/text/language"
)

const (
	// defaultPartSize is the default of [ReceiveOptions.PartSize].
	defaultPartSize = 16 << 20

	// maxSelected is how many files the frontend may announce at once, and maxPending how many of them may be
	// unfinished in total. The frontend walks through a large folder step by step, so that neither side has to
	// remember all of its files.
	maxSelected = 100
	maxPending  = 4 * maxSelected

	// keepFinished is how many finished files are remembered as long as the selection, because the frontend may have
	// missed the answer.
	keepFinished = maxPending

	// maxAtOnce is how many files of a selection may be sent or completing at the same time. The frontend keeps to it.
	maxAtOnce = 64

	// maxFileID limits the length of the id, which the frontend gives to a file.
	maxFileID = 64
)

// transferPatience is how long the files of a selection wait for a sign of the browser, before they are aborted.
const transferPatience = 30 * time.Minute

var (
	strFileTooLarge      = i18n.MustString("nago.transfer.too_large", i18n.Values{language.English: "The file is too large", language.German: "Die Datei ist zu groß"})
	strFileTooLargeDesc  = i18n.MustVarString("nago.transfer.too_large_desc", i18n.Values{language.English: "At most {max} are possible here.", language.German: "Hier sind höchstens {max} möglich."})
	strFileUndecided     = i18n.MustString("nago.transfer.undecided", i18n.Values{language.English: "The file has not been accepted", language.German: "Die Datei wurde nicht angenommen"})
	strFileUndecidedDesc = i18n.MustString("nago.transfer.undecided_desc", i18n.Values{language.English: "The application has not decided in time. Please try it again.", language.German: "Die Anwendung hat nicht rechtzeitig entschieden. Bitte versuchen Sie es erneut."})
	strWindowGone        = i18n.MustString("nago.transfer.window_gone", i18n.Values{language.English: "The page has lost its connection for too long", language.German: "Die Seite war zu lange ohne Verbindung"})
	strWindowGoneDesc    = i18n.MustString("nago.transfer.window_gone_desc", i18n.Values{language.English: "Please upload the file again.", language.German: "Bitte laden Sie die Datei erneut hoch."})
	strFileBadName       = i18n.MustString("nago.transfer.bad_name", i18n.Values{language.English: "The file name is not valid", language.German: "Der Dateiname ist nicht gültig"})
	strFileBadNameDesc   = i18n.MustString("nago.transfer.bad_name_desc", i18n.Values{language.English: "Please rename the file.", language.German: "Bitte benennen Sie die Datei um."})
)

// ErrTransferEnded is the cause of [FileReceiver.Abort] and of the context of a receiver, if the user has canceled the
// file, has left the page or has logged out, or if the browser has not been seen for too long. It is also returned by
// [SelectedFile.Receive], if it is too late.
var ErrTransferEnded = errors.New("the transfer of the file has ended")

// SelectedFile is a file, which the user has picked or dropped, but which has not been transferred yet, see
// [ImportFilesOptions.OnSelect]. Everything is claimed by the browser, so do not trust it. Each file must either be
// received or rejected, which may happen later and on any goroutine, see [ImportFilesOptions.DecideWithin].
type SelectedFile struct {
	// ID is unique for each selected file.
	ID string
	// Name is the name of the file without any folder.
	Name string
	// Path is the name including the folders, which the user has picked or dropped, e.g. "holiday/2026/beach.jpg".
	// It is relative, always separated by slashes and has neither empty elements nor "." or "..".
	Path string
	// MimeType is empty, if the browser does not know it.
	MimeType string
	Size     int64
	// Modified is the time of the last change of the file or zero, if unknown.
	Modified time.Time
	// Dir tells, that this is an empty folder, for which there is nothing to receive or reject.
	Dir bool

	transfer *transfer
}

// ReceiveOptions are the options of [SelectedFile.Receive].
type ReceiveOptions struct {
	// PartSize is the size of each part except the last one. The default is 16 MiB. A larger one repeats more, if the
	// connection gets lost, and a proxy in front of the application may limit the size of a request.
	PartSize int64
	// NeedsWindow is for a receiver, which is of no use without the window, e.g. because it only sets a state. If the
	// window is gone after a long interruption, the file fails, and the user is asked to repeat it.
	NeedsWindow bool
}

// FileReceiver receives the content of a [SelectedFile] in parts. The browser repeats a part, whose connection got
// lost, thus an upload of many hours survives an interruption. All methods are called one after another.
type FileReceiver interface {
	// Part must read r entirely, which has the bytes from the offset on. An error of r tells, that the connection got
	// lost. Then the receiver must forget the part, which comes again. Any other error aborts the file.
	Part(ctx context.Context, offset int64, r io.Reader) error

	// Complete is called once after the last part. An empty file has no part. Only when it returns without an error, the
	// user sees the file as transferred. Meanwhile, other files are received, so that many of them can be stored at
	// once, up to 64 of a selection.
	Complete(ctx context.Context) error

	// Abort is called once instead of a successful Complete, after an error of the receiver with that error, otherwise
	// with [ErrTransferEnded].
	Abort(cause error)
}

// Receive lets the browser send the content of the file to the receiver. It returns at once. The transfer belongs to
// the session and to the login of the user, not to the window: it continues while the window shows another page or
// while the connection is interrupted for up to 30 minutes. It ends, when the user cancels it, closes or reloads the
// page, logs in or out, or when the server ends. If it returns an error, e.g. because the user has already canceled the
// file, the receiver is not used.
func (f SelectedFile) Receive(r FileReceiver, opts ReceiveOptions) error {
	if r == nil {
		panic("receiver is required")
	}

	if opts.PartSize <= 0 {
		opts.PartSize = defaultPartSize
	}

	if f.transfer == nil {
		return ErrTransferEnded
	}

	return f.transfer.receive(r, opts)
}

// Reject refuses the file, whose content is then not transferred at all. The user sees the reason, see [xerror] for
// how it is presented. Without a reason the file is skipped silently, e.g. because it exists already.
func (f SelectedFile) Reject(reason error) {
	if f.transfer != nil {
		f.transfer.reject(reason)
	}
}

// ReceiveStreams returns an [ImportFilesOptions.OnSelect], which receives each file as a stream: receive is called on
// a goroutine of its own, as soon as it is the turn of the file, and reads it directly from the connection, without
// any copy in between. The reader waits for the browser while the connection is interrupted, and returns an error, when
// the transfer has ended. When receive returns nil, the file is transferred, even though it has not read everything.
func ReceiveStreams(receive func(ctx context.Context, file SelectedFile, r io.Reader) error) func(files []SelectedFile) {
	return func(files []SelectedFile) {
		for _, file := range files {
			if file.Dir {
				continue
			}

			// an error tells, that the file has been canceled already
			_ = file.Receive(ReceiveStream(func(ctx context.Context, r io.Reader) error {
				return receive(ctx, file, r)
			}), ReceiveOptions{})
		}
	}
}

// transferState is the state of a file as the frontend knows it.
type transferState string

const (
	transferWaiting    transferState = "waiting" // for the decision of the application
	transferReceiving  transferState = "receiving"
	transferCompleting transferState = "completing"
	transferDone       transferState = "done"
	transferSkipped    transferState = "skipped"
	transferFailed     transferState = "failed"
)

func (s transferState) finished() bool {
	return s == transferDone || s == transferSkipped || s == transferFailed
}

// transfer is the state of a selected file.
type transfer struct {
	sel  *selection
	key  string // the id of the frontend
	size int64

	decideUntil time.Time

	ctx    context.Context
	cancel context.CancelCauseFunc

	mutex    sync.Mutex
	state    transferState
	err      error
	title    string // of err for the user
	message  string
	receiver FileReceiver
	partSize int64
	bound    bool        // to the window, see ReceiveOptions.NeedsWindow
	offset   int64       // always at the start of a part
	part     *partReader // the running part
	busy     bool        // the receiver is running
	aborted  bool        // the receiver still has to be aborted, when it is not busy anymore
}

// update changes the state and tells it to all, who wait for it.
func (t *transfer) update(change func()) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	t.updateLocked(change)
}

func (t *transfer) updateLocked(change func()) {
	finished := t.state.finished()
	change()
	t.sel.updated(t, !finished && t.state.finished())
}

func (t *transfer) receive(r FileReceiver, opts ReceiveOptions) error {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	if t.state != transferWaiting {
		return ErrTransferEnded
	}

	t.sel.receivers.Add(1)
	t.updateLocked(func() {
		t.receiver = r
		t.partSize = opts.PartSize
		t.bound = opts.NeedsWindow
		t.state = transferReceiving
	})

	return nil
}

func (t *transfer) reject(reason error) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	if t.state != transferWaiting {
		return
	}

	t.updateLocked(func() {
		t.state = transferSkipped
		if reason != nil {
			t.setErrorLocked(reason)
		}
	})
}

func (t *transfer) setErrorLocked(err error) {
	t.state = transferFailed
	t.err = err
	if errors.Is(err, ErrTransferEnded) {
		return // the frontend knows the reason
	}

	p := xerror.PresentOrGeneric(t.sel.language, err)
	t.title, t.message = p.Title, p.Message

	// a refused file, e.g. because its name is taken, belongs to the normal operation. But even a recognized error may
	// have a technical cause, thus it is still a warning.
	level := slog.LevelError
	if p.Recognized() {
		level = slog.LevelWarn
	}

	slog.Log(t.sel.ctx, level, "cannot receive a file", "file", t.key, "token", p.Token(), "err", err)
}

// acceptPart gives the body with the bytes from the offset on to the receiver, unless another part is expected. The
// function interrupt ends a pending read of the body. It returns, when the body is not used anymore, while the
// receiver may still work on the part. It waits at most for the hold time, that the receiver is done with the former
// part.
//
// It returns an error, if the request is not what a frontend is supposed to send.
func (t *transfer) acceptPart(offset, length int64, body io.Reader, interrupt func(), hold time.Duration) error {
	timeout := time.NewTimer(hold)
	defer timeout.Stop()

	t.mutex.Lock()
	for t.busy {
		if t.part != nil {
			// the frontend has given up the former request of this part, which the server may not have noticed yet
			t.part.stop()
		}

		changed := t.sel.nextChange()
		t.mutex.Unlock()
		select {
		case <-changed:
		case <-timeout.C:
			return nil
		}
		t.mutex.Lock()
	}

	if t.state != transferReceiving || offset != t.offset {
		// the answer tells the expected part
		t.mutex.Unlock()
		return nil
	}

	// a request without a body may come without its length
	if t.size > 0 && length != min(t.partSize, t.size-offset) {
		t.mutex.Unlock()
		return errBadPart
	}

	if !t.sel.start(t) {
		t.mutex.Unlock()
		return errTooManyFiles
	}

	if t.size == 0 {
		// The frontend also sends an empty file, when it is its turn. Otherwise, it would overtake the others.
		t.updateLocked(t.completeLocked)
		t.mutex.Unlock()
		return nil
	}

	part := &partReader{body: body, left: length, interrupt: interrupt, released: make(chan struct{}), alive: t.sel.touch}
	receiver := t.receiver
	t.updateLocked(func() {
		t.part = part
		t.busy = true
	})
	t.mutex.Unlock()

	go func() {
		err := t.checkWindow()
		if err == nil {
			err = protect(func() error { return receiver.Part(t.ctx, offset, part) })
		}
		part.release()
		t.update(func() { t.partDone(part, length, err) })
	}()

	<-part.released
	return nil
}

// checkWindow returns an error, if the receiver needs a window, which does not exist anymore.
func (t *transfer) checkWindow() error {
	if !t.bound || t.sel.window() {
		return nil
	}

	return std.NewLocalizedError(strWindowGone.Get(t.sel.language), strWindowGoneDesc.Get(t.sel.language))
}

func (t *transfer) partDone(part *partReader, length int64, err error) {
	t.part = nil
	t.busy = false
	left, lost := part.outcome()
	switch {
	case t.aborted:
		t.abortLocked()
	case errors.Is(err, errStreamReturned):
		t.completeLocked()
	case lost:
		// the frontend sends the part again
	case err != nil:
		t.failLocked(err)
	case left > 0:
		t.failLocked(fmt.Errorf("the receiver %T has not read the part", t.receiver))
	default:
		t.offset += length
		if t.offset == t.size {
			t.completeLocked()
		}
	}
}

func (t *transfer) completeLocked() {
	t.state = transferCompleting
	t.busy = true
	t.sel.sent(t)
	receiver := t.receiver
	go func() {
		err := t.checkWindow()
		if err == nil {
			err = protect(func() error { return receiver.Complete(t.ctx) })
		}
		t.update(func() {
			t.busy = false
			switch {
			case err == nil:
				// a cancel came too late, because the receiver has the file
				t.state = transferDone
				t.receiver = nil // may hold the content, while the file is still remembered
				t.cancel(nil)
				t.sel.receivers.Done()
			case t.aborted:
				t.setErrorLocked(ErrTransferEnded)
				t.abortLocked()
			default:
				t.failLocked(err)
			}
		})
	}()
}

func (t *transfer) failLocked(err error) {
	t.setErrorLocked(err)
	t.abortLocked()
}

// abortLocked aborts the receiver, which must not be busy.
func (t *transfer) abortLocked() {
	t.aborted = false
	receiver, cause := t.receiver, t.err
	t.receiver = nil
	t.cancel(cause)
	go func() {
		defer t.sel.receivers.Done()

		_ = protect(func() error {
			receiver.Abort(cause)
			return nil
		})
	}()
}

// end aborts the file, if it is not finished. A receiver, which is already completing, decides itself, whether it is too
// late.
func (t *transfer) end(cause error) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	if t.state.finished() {
		return
	}

	if t.state == transferCompleting {
		t.aborted = true
		t.cancel(cause)
		return
	}

	t.updateLocked(func() {
		t.state = transferFailed
		t.err = cause
		t.cancel(cause)
		switch {
		case t.busy:
			t.aborted = true
			if t.part != nil {
				t.part.stop()
			}
		case t.receiver != nil:
			t.abortLocked()
		}
	})
}

// protect calls fn and returns its panic as an error, because the goroutine of a transfer must not end the process.
func protect(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic while receiving a file", "panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic while receiving a file: %v", r)
		}
	}()

	return fn()
}

// partReader reads a part from the body of a request.
type partReader struct {
	body      io.Reader
	interrupt func()
	alive     func() // tells, that the browser is still there

	mutex    sync.Mutex
	left     int64
	failed   error
	closed   bool
	released chan struct{} // closed, when the body is not used anymore
}

func (r *partReader) Read(p []byte) (int, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	if r.failed != nil {
		return 0, r.failed
	}

	if r.left == 0 {
		return 0, io.EOF
	}

	if r.closed {
		return 0, io.ErrClosedPipe
	}

	if int64(len(p)) > r.left {
		p = p[:r.left]
	}

	n, err := r.body.Read(p)
	r.left -= int64(n)
	r.alive()
	if r.left == 0 {
		// do not wait for the end of the body, which has no other content
		r.releaseLocked()
		return n, nil
	}

	if err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}

		r.failed = fmt.Errorf("the connection got lost: %w", err)
		r.releaseLocked()
		return n, r.failed
	}

	return n, nil
}

// Len is the number of bytes, which have not been read yet.
func (r *partReader) Len() int {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	return int(r.left)
}

// outcome returns how many bytes are left, and whether the connection got lost.
func (r *partReader) outcome() (left int64, lost bool) {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	return r.left, r.failed != nil
}

// stop ends a pending read and refuses any further one, if the body is still used.
func (r *partReader) stop() {
	select {
	case <-r.released:
		return
	default:
	}

	r.interrupt()
	go func() {
		// waits for the pending read
		r.mutex.Lock()
		defer r.mutex.Unlock()

		if !r.closed {
			r.failed = errPartGivenUp
			r.releaseLocked()
		}
	}()
}

func (r *partReader) release() {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	r.releaseLocked()
}

func (r *partReader) releaseLocked() {
	if !r.closed {
		r.closed = true
		close(r.released)
	}
}

// transferOwner is the login, to which a selection belongs. Without a login, it ends with the next one of the session.
type transferOwner struct {
	session         session.ID
	user            user.ID
	authenticatedAt int64 // nanoseconds, because a [time.Time] is not comparable
}

// selection are the files, which a user has picked or dropped at once. Its options are those, which the user has seen
// at that moment: a later rendering may replace the options of the same id, e.g. with those of another folder.
type selection struct {
	token    string // a secret of the frontend
	owner    transferOwner
	scope    proto.ScopeID
	options  ImportFilesOptions
	language i18n.Bundler
	app      context.Context // of the application
	ctx      context.Context
	cancel   context.CancelFunc
	forget   func()
	window   func() bool  // tells, whether the window still exists
	contact  atomic.Int64 // the last sign of the frontend

	receivers *sync.WaitGroup // of all selections

	// completion lets OnCompletion run for one file after another
	completion sync.Mutex

	ending  sync.Once
	mutex   sync.Mutex
	ended   bool
	changed chan struct{} // closed and replaced with each change of a file
	seen    int           // how many files have been announced
	files   map[string]*transfer
	pending int
	running map[*transfer]struct{} // the files, whose content is on its way, see parallel
	// completing are the files, which have been sent, but do not keep others from being sent
	completing map[*transfer]struct{}
	done       []string // the keys of the finished files, the oldest first
	announced  [][]SelectedFile
	selecting  bool
}

// languageOf is a [i18n.Bundler].
type languageOf struct{ bundle *i18n.Bundle }

func (l languageOf) Bundle() *i18n.Bundle { return l.bundle }

func newSelection(ctx context.Context, token string, entry importEntry) *selection {
	s := &selection{
		token:    token,
		options:  entry.options,
		language: entry.locale,
		window:   entry.alive,
		forget:   func() {},
		files:    map[string]*transfer{},
		running:  map[*transfer]struct{}{},
		changed:  make(chan struct{}),

		completing: map[*transfer]struct{}{},
		receivers:  &sync.WaitGroup{},
	}

	// the end of the application ends each file with its cause, see watch
	s.app = ctx
	s.ctx, s.cancel = context.WithCancel(context.WithoutCancel(ctx))
	if s.options.OnSelect == nil {
		s.options.OnSelect = s.receiveCompletely
	}

	s.touch()
	return s
}

// idle tells, that all files are finished.
func (s *selection) idle() bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.pending == 0
}

// parallel is how many files the frontend sends at once. OnCompletion expects one file after another in their order.
func (s *selection) parallel() int {
	if s.options.OnCompletion != nil {
		return 1
	}

	return 2
}

func (s *selection) touch() {
	s.contact.Store(time.Now().UnixNano())
}

// watch looks for files, which nobody cares about anymore.
func (s *selection) watch() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.app.Done():
			s.end(ErrTransferEnded)
			return
		case now := <-ticker.C:
			s.endStale(now)
		}
	}
}

// endStale ends everything, if the browser has not been seen for too long at the given time, and rejects the files,
// about which the application has not decided in time.
func (s *selection) endStale(now time.Time) {
	if now.Sub(time.Unix(0, s.contact.Load())) > transferPatience {
		slog.Warn("the browser has not been seen for too long, so its uploads are aborted")
		s.end(ErrTransferEnded)
		return
	}

	var undecided []*transfer
	s.mutex.Lock()
	for _, t := range s.files {
		if now.After(t.decideUntil) {
			undecided = append(undecided, t)
		}
	}
	s.mutex.Unlock()

	for _, t := range undecided {
		// ignored, if there is a decision
		t.reject(std.NewLocalizedError(strFileUndecided.Get(s.language), strFileUndecidedDesc.Get(s.language)))
	}
}

// start tells, whether the content of the file may be sent now, beside the other ones.
func (s *selection) start(t *transfer) bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if _, ok := s.running[t]; ok {
		return true
	}

	if len(s.running) >= s.parallel() || len(s.running)+len(s.completing) >= maxAtOnce {
		return false
	}

	s.running[t] = struct{}{}
	return true
}

// sent lets the frontend send the next file, while this one is completing. Thus, a receiver can store many small files
// at once. With OnCompletion, the order counts.
func (s *selection) sent(t *transfer) {
	if s.parallel() == 1 {
		return
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	delete(s.running, t)
	s.completing[t] = struct{}{}
}

// announcedFile is a file as announced by the frontend.
type announcedFile struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	MimeType string `json:"type"`
	Modified int64  `json:"modified"` // milliseconds since the epoch
	Dir      bool   `json:"dir"`
}

var (
	errTooManyFiles = errors.New("too many files at once")
	errBadPart      = errors.New("the part has not the expected size")
	errPartGivenUp  = errors.New("the browser has given up the request of the part")
)

// announce asks the application for its decision about the files. Those, which are known already, are ignored, because
// the frontend repeats a request without an answer.
func (s *selection) announce(files []announcedFile) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.ended {
		return ErrTransferEnded
	}

	fresh := map[string]announcedFile{}
	for _, file := range files {
		if file.ID == "" || len(file.ID) > maxFileID || !s.options.Directories && (file.Dir || strings.Contains(file.Path, "/")) {
			return errBadPart
		}

		if _, ok := s.files[file.ID]; !ok {
			fresh[file.ID] = file
		}
	}

	if len(files) > maxSelected || s.pending+len(fresh) > maxPending || !s.options.Multiple && !s.options.Directories && s.seen+len(fresh) > 1 {
		return errTooManyFiles
	}

	var selected []SelectedFile
	for _, file := range files {
		if _, ok := fresh[file.ID]; !ok {
			continue
		}

		delete(fresh, file.ID)
		t := &transfer{sel: s, key: file.ID, size: file.Size, state: transferWaiting, decideUntil: time.Now().Add(s.options.DecideWithin)}
		t.ctx, t.cancel = context.WithCancelCause(s.ctx)
		s.files[file.ID] = t
		s.pending++
		s.seen++

		sf := SelectedFile{ID: data.RandIdent[string](), Name: path.Base(file.Path), Path: file.Path, MimeType: file.MimeType, Size: file.Size, Dir: file.Dir, transfer: t}
		if file.Modified > 0 {
			sf.Modified = time.UnixMilli(file.Modified)
		}

		switch {
		case !validPath(file.Path) || file.Size < 0:
			s.settle(t, transferFailed, std.NewLocalizedError(strFileBadName.Get(s.language), strFileBadNameDesc.Get(s.language)))
			continue
		case file.Dir:
			s.settle(t, transferSkipped, nil)
		case s.options.MaxBytes > 0 && file.Size > s.options.MaxBytes:
			s.settle(t, transferFailed, std.NewLocalizedError(strFileTooLarge.Get(s.language), strFileTooLargeDesc.Get(s.language, i18n.String("max", xstrings.FormatByteSize(s.language.Bundle().Tag(), s.options.MaxBytes, 1)))))
			continue
		}

		selected = append(selected, sf)
	}

	if len(selected) > 0 {
		s.announced = append(s.announced, selected)
		if !s.selecting {
			s.selecting = true
			go s.selectAnnounced()
		}
	}

	return nil
}

// settle finishes a new file, about which the application has nothing to decide.
func (s *selection) settle(t *transfer, state transferState, err error) {
	t.state = state
	if err != nil {
		t.setErrorLocked(err)
	}

	t.cancel(nil)
	s.finishedLocked(t)
}

// selectAnnounced calls OnSelect with one group of files after another.
func (s *selection) selectAnnounced() {
	for {
		s.mutex.Lock()
		if len(s.announced) == 0 || s.ended {
			s.announced = nil
			s.selecting = false
			s.mutex.Unlock()
			return
		}

		files := s.announced[0]
		s.announced = s.announced[1:]
		s.mutex.Unlock()

		err := protect(func() error {
			s.options.OnSelect(files)
			return nil
		})
		if err != nil {
			for _, file := range files {
				file.Reject(err)
			}
		}
	}
}

// updated tells the change of a file to all, who wait for it.
func (s *selection) updated(t *transfer, finished bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if finished {
		s.finishedLocked(t)
	}

	close(s.changed)
	s.changed = make(chan struct{})
}

// nextChange is closed with the next change of any file.
func (s *selection) nextChange() <-chan struct{} {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.changed
}

func (s *selection) finishedLocked(t *transfer) {
	s.pending--
	delete(s.running, t)
	delete(s.completing, t)
	s.done = append(s.done, t.key)
	for len(s.done) > keepFinished {
		delete(s.files, s.done[0])
		s.done = s.done[1:]
	}
}

func (s *selection) file(key string) (*transfer, bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	t, ok := s.files[key]
	return t, ok
}

// end aborts all files, which are not finished. It returns, after all of them know it.
func (s *selection) end(cause error) {
	s.ending.Do(func() {
		s.mutex.Lock()
		s.ended = true
		files := slices.Collect(maps.Values(s.files))
		s.mutex.Unlock()

		for _, t := range files {
			t.end(cause)
		}

		s.cancel()
		s.forget()
	})
}

// fileStatus is the state of a file as told to the frontend.
type fileStatus struct {
	ID       string        `json:"id"`
	State    transferState `json:"state"`
	Offset   int64         `json:"offset"`
	PartSize int64         `json:"partSize,omitempty"`
	// Busy tells, that the receiver still works on the former part.
	Busy    bool   `json:"busy,omitempty"`
	Title   string `json:"title,omitempty"`
	Message string `json:"message,omitempty"`
}

// waiting tells, that the frontend can only wait.
func (f fileStatus) waiting() bool {
	return f.Busy || f.State == transferWaiting || f.State == transferCompleting
}

func (t *transfer) status() fileStatus {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	return fileStatus{
		ID:       t.key,
		State:    t.state,
		Offset:   t.offset,
		PartSize: t.partSize,
		Busy:     t.busy && t.state == transferReceiving,
		Title:    t.title,
		Message:  t.message,
	}
}

// settleTime is how long await collects further decisions after the first one, because an application usually decides
// about all files of a selection at once.
const settleTime = 25 * time.Millisecond

// await returns the states of the files with the given keys, as soon as the frontend can go on with one of them, thus
// waits returns false for it, at the latest after the hold time. It does not know a file, which is finished for long.
func (s *selection) await(ctx context.Context, keys []string, hold time.Duration, waits func(fileStatus) bool) []fileStatus {
	timeout := time.NewTimer(hold)
	defer timeout.Stop()

	expired := hold <= 0
	settling := false
	for {
		changed := s.nextChange()
		res := make([]fileStatus, 0, len(keys))
		waiting, ready := false, false
		for _, key := range keys {
			if t, ok := s.file(key); ok {
				status := t.status()
				res = append(res, status)
				waiting = waiting || waits(status)
				ready = ready || !waits(status)
			}
		}

		if expired || !waiting {
			return res
		}

		if ready && !settling {
			settling = true
			timeout.Reset(settleTime)
		}

		select {
		case <-changed:
		case <-timeout.C:
			expired = true
		case <-ctx.Done():
			expired = true
		}
	}
}

// validPath tells, whether the path is relative, is separated by slashes and stays below its root.
func validPath(p string) bool {
	if p == "" || len(p) > 4096 || strings.ContainsRune(p, 0) || !filepath.IsLocal(p) {
		return false
	}

	for name := range strings.SplitSeq(p, "/") {
		if name == "" || name == "." || name == ".." {
			return false
		}
	}

	return true
}
