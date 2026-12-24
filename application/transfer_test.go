// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// uploadRecorder is a [core.FileReceiver], which remembers everything.
type uploadRecorder struct {
	mutex    sync.Mutex
	content  bytes.Buffer
	calls    []string
	aborted  error
	partErr  error
	complete func(ctx context.Context) error
	ctx      context.Context
}

func (r *uploadRecorder) Part(ctx context.Context, offset int64, src io.Reader) error {
	buf, err := io.ReadAll(src)

	r.mutex.Lock()
	defer r.mutex.Unlock()

	r.ctx = ctx
	if err != nil {
		r.calls = append(r.calls, "lost")
		return err
	}

	if r.partErr != nil {
		return r.partErr
	}

	if offset != int64(r.content.Len()) {
		return fmt.Errorf("unexpected offset %d instead of %d", offset, r.content.Len())
	}

	r.content.Write(buf)
	r.calls = append(r.calls, fmt.Sprintf("part %d", len(buf)))
	return nil
}

func (r *uploadRecorder) Complete(ctx context.Context) error {
	var err error
	if r.complete != nil {
		err = r.complete(ctx)
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()

	r.calls = append(r.calls, "complete")
	return err
}

func (r *uploadRecorder) Abort(cause error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	r.aborted = cause
	r.calls = append(r.calls, "abort")
}

func (r *uploadRecorder) got() []string {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	return slices.Clone(r.calls)
}

func (r *uploadRecorder) expect(t *testing.T, want ...string) {
	t.Helper()

	eventually(t, func() error {
		if got := r.got(); !reflect.DeepEqual(got, want) {
			return fmt.Errorf("want the calls %q, got %q", want, got)
		}

		return nil
	})
}

func eventually(t *testing.T, check func() error) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		err := check()
		if err == nil {
			return
		}

		if time.Now().After(deadline) {
			t.Fatal(err)
		}

		time.Sleep(2 * time.Millisecond)
	}
}

func content(size int) []byte {
	buf := make([]byte, size)
	_, _ = rand.NewChaCha8([32]byte{byte(size)}).Read(buf)
	return buf
}

// uploadApp has a page with an import, whose options may be changed at any time.
type uploadApp struct {
	*linkServer
	options atomic.Pointer[core.ImportFilesOptions]
	p       user.ID
}

func serveUploads(t *testing.T, options core.ImportFilesOptions) *uploadApp {
	app := &uploadApp{}
	app.options.Store(&options)
	app.linkServer = serveLinks(t, func(cfg *application.Configurator) {
		cfg.RootView(".", func(wnd core.Window) core.View {
			opts := *app.options.Load()
			opts.ID = "import"
			core.AcceptFiles(wnd, opts)
			count := core.AutoState[int](wnd)
			return ui.VStack(ui.Text("user: "+who(wnd)), ui.PrimaryButton(func() { count.Set(count.Get() + 1) }).Title("render"), ui.Text(fmt.Sprintf("count: %d", count.Get())))
		})
	})
	app.p = app.person("p@example.com")
	app.login(sidP, app.p)
	app.login(sidP2, app.p)
	app.login(sidQ, app.person("q@example.com"))
	return app
}

func (a *uploadApp) open(opts ...nagotest.OpenOption) *nagotest.Window {
	return nagotest.Dial(a.t, a.base, ".", append([]nagotest.OpenOption{nagotest.Session(string(sidP))}, opts...)...)
}

// receiveAll receives each file by a uploadRecorder of its own.
func receiveAll(partSize int64) (core.ImportFilesOptions, func(name string) *uploadRecorder) {
	var mutex sync.Mutex
	recorders := map[string]*uploadRecorder{}
	of := func(name string) *uploadRecorder {
		mutex.Lock()
		defer mutex.Unlock()

		if recorders[name] == nil {
			recorders[name] = &uploadRecorder{}
		}

		return recorders[name]
	}

	return core.ImportFilesOptions{Multiple: true, OnSelect: func(files []core.SelectedFile) {
		for _, file := range files {
			if err := file.Receive(of(file.Path), core.ReceiveOptions{PartSize: partSize}); err != nil {
				of(file.Path).Abort(err)
			}
		}
	}}, of
}

func TestTransferSendsPartsAndRepeatsLostOnes(t *testing.T) {
	t.Parallel()

	opts, of := receiveAll(100)
	w := serveUploads(t, opts).open()
	want := content(250)
	u := w.Pick("import", nagotest.DesktopFile{Path: "a.bin", Content: want}, nagotest.DesktopFile{Path: "empty.txt"})

	if s := u.SendPart(0); s.Offset != 100 || s.PartSize != 100 || s.State != "receiving" {
		t.Fatalf("unexpected status: %+v", s)
	}

	for _, lost := range []int64{0, 1, 99} {
		if s := u.LosePart(0, lost); s.Offset != 100 || s.State != "receiving" {
			t.Fatalf("the part must be sent again: %+v", s)
		}
	}

	u.Send()
	for i := range 2 {
		if s := u.Status(i); s.State != "done" {
			t.Fatalf("unexpected status: %+v", s)
		}
	}

	of("a.bin").expect(t, "part 100", "lost", "lost", "lost", "part 100", "part 50", "complete")
	of("empty.txt").expect(t, "complete")
	if got := of("a.bin").content.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("unexpected content")
	}

	if !u.Known() {
		t.Fatal("the browser must be able to ask for the result, if it missed the answer")
	}
}

// A stream must neither see a lost connection nor any byte twice.
func TestTransferStreamsWithoutNoticingALostConnection(t *testing.T) {
	t.Parallel()

	want := content(40<<20 + 7)
	sum := make(chan [32]byte, 1)
	w := serveUploads(t, core.ImportFilesOptions{OnSelect: core.ReceiveStreams(func(_ context.Context, file core.SelectedFile, r io.Reader) error {
		h := sha256.New()
		if n, err := io.CopyBuffer(struct{ io.Writer }{h}, struct{ io.Reader }{r}, make([]byte, 10_001)); err != nil || n != file.Size {
			return fmt.Errorf("copied %d: %w", n, err)
		}

		sum <- [32]byte(h.Sum(nil))
		return nil
	})}).open()

	u := w.Pick("import", nagotest.DesktopFile{Path: "a.bin", Content: want})
	u.LosePart(0, 0)
	u.LosePart(0, 5<<20+1)
	u.LosePart(0, 5<<20)
	u.LosePart(0, 7<<20)
	u.SendPart(0)
	u.LosePart(0, 1)
	u.Send()

	if s := u.Status(0); s.State != "done" {
		t.Fatalf("unexpected status: %+v", s)
	}

	if got := <-sum; got != sha256.Sum256(want) {
		t.Fatal("the content is wrong")
	}
}

func TestTransferStreamMayReturnEarly(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		read int64
		err  error
		want string
	}{
		"without reading":        {want: "done"},
		"within the first part":  {read: 10, want: "done"},
		"at the end of the part": {read: 16 << 20, want: "done"},
		"within the second part": {read: 17 << 20, want: "done"},
		"with an error":          {read: 17 << 20, err: std.NewLocalizedError("Voll", "Der Speicher ist voll."), want: "failed"},
	} {
		t.Run(name, func(t *testing.T) {
			w := serveUploads(t, core.ImportFilesOptions{OnSelect: core.ReceiveStreams(func(_ context.Context, file core.SelectedFile, r io.Reader) error {
				if _, err := io.CopyN(io.Discard, r, tt.read); err != nil {
					return err
				}

				return tt.err
			})}).open()

			u := w.Pick("import", nagotest.DesktopFile{Path: "a.bin", Size: 50 << 20})
			// a refused part looks like a lost connection, but the status tells the result
			deadline := time.Now().Add(10 * time.Second)
			s := u.Status(0)
			for ; !s.Finished() && time.Now().Before(deadline); s = u.Status(0) {
				u.TrySendPart(0)
			}

			if s.State != tt.want || tt.err != nil && s.Message != "Der Speicher ist voll." {
				t.Fatalf("unexpected status: %+v", s)
			}
		})
	}
}

func TestTransferDecidesAboutEachFile(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex
	var seen []core.SelectedFile
	w := serveUploads(t, core.ImportFilesOptions{Multiple: true, Directories: true, MaxBytes: 1000, OnSelect: func(files []core.SelectedFile) {
		mutex.Lock()
		defer mutex.Unlock()

		seen = append(seen, files...)
		for _, file := range files {
			switch file.Name {
			case "same.txt":
				file.Reject(nil)
			case "denied.txt":
				file.Reject(std.NewLocalizedError("Nicht erlaubt", "Hier nicht."))
			default:
				_ = file.Receive(&uploadRecorder{}, core.ReceiveOptions{})
			}
		}
	}}).open()

	modified := time.Date(2026, 12, 23, 10, 0, 0, int(5*time.Millisecond), time.UTC)
	u := w.Pick("import",
		nagotest.DesktopFile{Path: "a/b/ok.txt", Size: 1000, MimeType: "text/plain", Modified: modified},
		nagotest.DesktopFile{Path: "a/same.txt", Size: 1},
		nagotest.DesktopFile{Path: "a/denied.txt", Size: 1},
		nagotest.DesktopFile{Path: "a/large.txt", Size: 1001},
		nagotest.DesktopFile{Path: "a/../../etc/passwd", Size: 1},
		nagotest.DesktopFile{Path: "/abs", Size: 1},
		nagotest.DesktopFile{Path: "a/empty", Dir: true},
	)

	type row struct{ state, title string }
	var got []row
	for i := range 7 {
		s := u.Status(i)
		got = append(got, row{s.State, s.Title})
	}

	want := []row{{"receiving", ""}, {"skipped", ""}, {"failed", "Nicht erlaubt"}, {"failed", "Die Datei ist zu groß"}, {"failed", "Der Dateiname ist nicht gültig"}, {"failed", "Der Dateiname ist nicht gültig"}, {"skipped", ""}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %+v, got %+v", want, got)
	}

	mutex.Lock()
	defer mutex.Unlock()

	var paths []string
	for _, file := range seen {
		paths = append(paths, file.Path)
	}

	if want := []string{"a/b/ok.txt", "a/same.txt", "a/denied.txt", "a/empty"}; !slices.Equal(paths, want) {
		t.Fatalf("want %q, got %q", want, paths)
	}

	if f := seen[0]; f.Name != "ok.txt" || f.Size != 1000 || f.MimeType != "text/plain" || !f.Modified.Equal(modified) || f.Dir || !seen[3].Dir {
		t.Fatalf("unexpected file: %+v", f)
	}
}

// Whatever is rendered after the selection, the files belong to the options, which the user has seen.
func TestTransferSurvivesRenderingsAndALostWindow(t *testing.T) {
	t.Parallel()

	first, ofFirst := receiveAll(100)
	second, ofSecond := receiveAll(100)
	app := serveUploads(t, first)
	w := app.open()
	u := w.Pick("import", nagotest.DesktopFile{Path: "a.bin", Content: content(300)})
	u.SendPart(0)

	app.options.Store(&second)
	w.Click(w.Find(nagotest.Text("render")))
	w.Find(nagotest.Text("count: 1"))
	u.SendPart(0)

	w.Reconnect()
	u.Add(nagotest.DesktopFile{Path: "b.bin", Content: content(10)})
	u.Send()

	ofFirst("a.bin").expect(t, "part 100", "part 100", "part 100", "complete")
	ofFirst("b.bin").expect(t, "part 10", "complete")
	if got := ofSecond("b.bin").got(); len(got) != 0 {
		t.Fatalf("a rendering must not change the target: %q", got)
	}
}

func TestTransferEnds(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		end   func(app *uploadApp, w *nagotest.Window, u *nagotest.Upload)
		known bool
	}{
		"by a cancel of the file": {known: true, end: func(_ *uploadApp, _ *nagotest.Window, u *nagotest.Upload) { u.Cancel(0, 1) }},
		"by a cancel of all":      {end: func(_ *uploadApp, _ *nagotest.Window, u *nagotest.Upload) { u.Cancel() }},
		"by a logout":             {end: func(app *uploadApp, _ *nagotest.Window, _ *nagotest.Upload) { app.logout(sidP) }},
		"by a logout and a login of the same user": {end: func(app *uploadApp, _ *nagotest.Window, _ *nagotest.Upload) {
			app.logout(sidP)
			app.login(sidP, app.p)
		}},
		"by closing the page": {end: func(app *uploadApp, w *nagotest.Window, _ *nagotest.Upload) {
			if !app.app.DestroyScope(w.ScopeID()) {
				t.Error("unknown window")
			}
		}},
		"without a sign of the browser": {end: func(app *uploadApp, _ *nagotest.Window, _ *nagotest.Upload) {
			app.app.EndStaleTransfers(time.Now().Add(31 * time.Minute))
		}},
		"when the application ends": {end: func(app *uploadApp, _ *nagotest.Window, _ *nagotest.Upload) { app.app.Destroy() }},
	} {
		t.Run(name, func(t *testing.T) {
			opts, of := receiveAll(100)
			app := serveUploads(t, opts)
			w := app.open()
			u := w.Pick("import", nagotest.DesktopFile{Path: "a.bin", Size: 1000}, nagotest.DesktopFile{Path: "b.bin", Size: 1000})
			u.SendPart(0)
			u.Status(1)

			tt.end(app, w, u)
			of("a.bin").expect(t, "part 100", "abort")
			of("b.bin").expect(t, "abort")
			if err := of("a.bin").aborted; !errors.Is(err, core.ErrTransferEnded) {
				t.Fatalf("unexpected cause: %v", err)
			}

			if err := context.Cause(of("a.bin").ctx); !errors.Is(err, core.ErrTransferEnded) {
				t.Fatalf("unexpected cause of the context: %v", err)
			}

			if known := u.Known(); known != tt.known {
				t.Fatalf("known: want %v, got %v", tt.known, known)
			}

			// e.g. a request, which has been on its way
			if status := u.TryAdd(nagotest.DesktopFile{Path: "late"}); (status == http.StatusOK) != tt.known {
				t.Fatalf("unexpected status of a late request: %d", status)
			}
		})
	}
}

// A window without a login is bound to its session, until somebody logs in.
func TestTransferEndsWithTheNextLogin(t *testing.T) {
	t.Parallel()

	opts, of := receiveAll(100)
	app := serveUploads(t, opts)
	w := app.open(nagotest.Session(string(sidAnon)))
	u := w.Pick("import", nagotest.DesktopFile{Path: "a.bin", Size: 1000})
	u.SendPart(0)
	app.login(sidAnon, app.person("new@example.com"))
	if u.Known() {
		t.Fatal("the transfer must have ended")
	}

	of("a.bin").expect(t, "part 100", "abort")
}

// A page still shows, what has been rendered for the former user, when another one logs in without a logout before.
// Its import works on behalf of the former user, thus it is refused, even if the page is rendered again.
func TestTransferRequiresTheLoginOfThePage(t *testing.T) {
	t.Parallel()

	var selected atomic.Int64
	app := serveUploads(t, core.ImportFilesOptions{OnSelect: func([]core.SelectedFile) { selected.Add(1) }})
	w := app.open()
	expect := func(when string, w *nagotest.Window, want int) {
		t.Helper()

		if status := w.NewUpload("import").TryAdd(nagotest.DesktopFile{Path: "a"}); status != want {
			t.Fatalf("%s: want the status %d, got %d", when, want, status)
		}
	}

	expect("at first", w, http.StatusOK)
	app.login(sidP, app.p)
	expect("after a new login of the same user", w, http.StatusNotFound)
	w.Click(w.Find(nagotest.Text("render")))
	w.Find(nagotest.Text("count: 1"))
	expect("rendered for the new login", w, http.StatusOK)

	app.login(sidP, app.person("another@example.com"))
	expect("after the login of another user", w, http.StatusNotFound)
	w.Click(w.Find(nagotest.Text("render")))
	w.Find(nagotest.Text("count: 2"))
	w.Find(nagotest.Text("user: p@example.com"))
	expect("rendered again for the former user", w, http.StatusNotFound)

	next := app.open()
	next.Find(nagotest.Text("user: another@example.com"))
	expect("a new page", next, http.StatusOK)

	eventually(t, func() error {
		if n := selected.Load(); n != 3 {
			return fmt.Errorf("want 3 calls of OnSelect, got %d", n)
		}

		return nil
	})
}

// After a logout, an open page shows, what an anonymous user may see. Its import belongs to nobody then.
func TestTransferOfThePageAfterALogout(t *testing.T) {
	t.Parallel()

	app := serveUploads(t, core.ImportFilesOptions{OnSelect: func([]core.SelectedFile) {}})
	w := app.open()
	former := w.Pick("import", nagotest.DesktopFile{Path: "a"})
	app.logout(sidP)
	w.WaitFor(nagotest.Text("user: anonymous"), 5*time.Second)
	if former.Known() {
		t.Fatal("the upload of the former user must have ended")
	}

	if status := w.NewUpload("import").TryAdd(nagotest.DesktopFile{Path: "a"}); status != http.StatusOK {
		t.Fatalf("unexpected status %d", status)
	}
}

func TestTransferCanceledBeforeItsFirstRequest(t *testing.T) {
	t.Parallel()

	opts, _ := receiveAll(100)
	u := serveUploads(t, opts).open().NewUpload("import")
	u.Cancel()
	if status := u.TryAdd(nagotest.DesktopFile{Path: "a"}); status != http.StatusNotFound {
		t.Fatalf("unexpected status %d", status)
	}
}

// A finished file is still remembered for a browser, which has missed the answer, but its receiver may be large.
func TestTransferForgetsFinishedReceivers(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex
	var receivers []weak.Pointer[uploadRecorder]
	app := serveUploads(t, core.ImportFilesOptions{Multiple: true, OnSelect: func(files []core.SelectedFile) {
		for _, file := range files {
			r := &uploadRecorder{}
			if file.Name == "fails" {
				r.partErr = errors.New("failed")
			}

			_ = file.Receive(r, core.ReceiveOptions{})
			mutex.Lock()
			receivers = append(receivers, weak.Make(r))
			mutex.Unlock()
		}
	}})
	u := app.open().Pick("import", nagotest.DesktopFile{Path: "ok", Size: 10}, nagotest.DesktopFile{Path: "fails", Size: 10})
	u.Send()
	eventually(t, func() error {
		runtime.GC()
		mutex.Lock()
		defer mutex.Unlock()

		for i, r := range receivers {
			if r.Value() != nil {
				return fmt.Errorf("the receiver %d is still in memory", i)
			}
		}

		return nil
	})

	if s := u.Status(0); s.State != "done" {
		t.Fatalf("unexpected status %+v", s)
	}
}

// The stores are closed by a destructor of the application.
func TestTransferEndsBeforeTheStoresClose(t *testing.T) {
	t.Parallel()

	var closed atomic.Bool
	opts := core.ImportFilesOptions{OnSelect: core.ReceiveStreams(func(_ context.Context, _ core.SelectedFile, r io.Reader) error {
		_, err := io.Copy(io.Discard, r)
		time.Sleep(20 * time.Millisecond)
		if closed.Load() {
			t.Error("the store is already closed")
		}

		return err
	})}
	app := serveUploads(t, opts)
	app.app.AddDestructor(func() { closed.Store(true) })
	app.open().Pick("import", nagotest.DesktopFile{Path: "a", Size: 40 << 20}).SendPart(0)
	app.app.Destroy()
	if !closed.Load() {
		t.Fatal("the destructor must run")
	}
}

func TestTransferOnlyByItsSession(t *testing.T) {
	t.Parallel()

	opts, of := receiveAll(100)
	app := serveUploads(t, opts)
	w := app.open()
	u := w.Pick("import", nagotest.DesktopFile{Path: "a.bin", Size: 1000})
	u.Status(0)

	unknown := func(sid, token, name, body string) (int, string) {
		header := http.Header{"X-Nago-Transfer": {token}, "X-Nago-File": {"0"}, "X-Nago-Offset": {"0"}}
		status, _, resp, err := newBrowser(t, app.base, session.ID(sid)).post(core.TransferEndpoint+name, nil, header, []byte(body))
		if err != nil {
			t.Fatal(err)
		}

		return status, string(resp)
	}

	part := strings.Repeat("x", 100)
	announce := fmt.Sprintf(`{"scope":%q,"receiver":"import","files":[{"id":"9","path":"evil","size":1}]}`, w.ScopeID())
	for _, sid := range []string{string(sidP2), string(sidQ), string(sidAnon), ""} {
		for name, body := range map[string]string{"status": `{"files":["0"]}`, "part": part, "select": announce} {
			status, answer := unknown(sid, u.Token(), name, body)
			wantStatus, want := unknown(sid, strings.Repeat("0", 32), name, body)
			if status != http.StatusNotFound || status != wantStatus || answer != want {
				t.Errorf("%s of session %q: got %d %q, want %d %q", name, sid, status, answer, wantStatus, want)
			}
		}

		if status, _ := unknown(sid, "", "end", fmt.Sprintf(`{"token":%q}`, u.Token())); status != http.StatusNoContent {
			t.Errorf("unexpected status %d", status)
		}
	}

	u.Send()
	if got := of("a.bin").got(); len(got) != 11 {
		t.Fatalf("the transfer must not notice anything: %q", got)
	}
}

// TestTransferWatchesAllSelections checks, that a single request tells the decision about any of many selections at once.
func TestTransferWatchesAllSelections(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex
	undecided := map[string]core.SelectedFile{}
	app := serveUploads(t, core.ImportFilesOptions{Multiple: true, OnSelect: func(files []core.SelectedFile) {
		mutex.Lock()
		defer mutex.Unlock()

		for _, file := range files {
			undecided[file.Name] = file
		}
	}})

	type selection struct {
		Token string   `json:"token"`
		Files []string `json:"files"`
	}

	// watch returns the states of all selections, separated by a space, and how long it took
	watch := func(sid session.ID, wait time.Duration, selections ...selection) (string, time.Duration) {
		body, err := json.Marshal(map[string]any{"selections": selections, "wait": wait.Milliseconds()})
		if err != nil {
			t.Error(err)
			return "", 0
		}

		start := time.Now()
		status, _, resp, err := newBrowser(t, app.base, sid).post(core.TransferEndpoint+"watch", nil, nil, body)
		if err != nil || status != http.StatusOK {
			return fmt.Sprint(status, err), time.Since(start)
		}

		var res struct {
			Selections []struct {
				Ended bool                    `json:"ended"`
				Files []nagotest.UploadStatus `json:"files"`
			} `json:"selections"`
		}
		if err := json.Unmarshal(resp, &res); err != nil {
			t.Error(err)
		}

		var states []string
		for _, s := range res.Selections {
			state := "-"
			if s.Ended {
				state = "ended"
			}

			for _, file := range s.Files {
				state = file.State
			}

			states = append(states, state)
		}

		return strings.Join(states, " "), time.Since(start)
	}

	w := app.open()
	var uploads []*nagotest.Upload
	var all []selection
	for i := range 31 {
		u := w.Pick("import", nagotest.DesktopFile{Path: strconv.Itoa(i), Size: 10})
		uploads = append(uploads, u)
		all = append(all, selection{Token: u.Token(), Files: []string{"0"}})
	}

	// this one has nothing to ask for, but wants to stay known
	idle := w.NewUpload("import")
	idle.Add()
	all = append(all, selection{Token: idle.Token(), Files: []string{}})

	waiting := func(n int) string { return strings.TrimSpace(strings.Repeat("waiting ", n)) }
	if got, took := watch(sidP, 200*time.Millisecond, all...); got != waiting(31)+" -" || took < 200*time.Millisecond {
		t.Fatalf("nothing is decided, got %q after %v", got, took)
	}

	// the decision about the last one ends the waiting
	go func() {
		time.Sleep(100 * time.Millisecond)
		mutex.Lock()
		defer mutex.Unlock()
		undecided["30"].Reject(nil)
	}()
	if got, took := watch(sidP, 4*time.Second, all...); got != waiting(30)+" skipped -" || took > 2*time.Second {
		t.Fatalf("the last one is decided, got %q after %v", got, took)
	}

	// so does the end of one
	go func() {
		time.Sleep(100 * time.Millisecond)
		uploads[0].Cancel()
	}()
	if got, took := watch(sidP, 4*time.Second, all[:3]...); got != "failed waiting waiting" || took > 2*time.Second {
		t.Fatalf("the first one has ended, got %q after %v", got, took)
	}

	// an ended one is told at once, even if the others wait
	if got, took := watch(sidP, 4*time.Second, all[:3]...); got != "ended waiting waiting" || took > 2*time.Second {
		t.Fatalf("the first one has ended, got %q after %v", got, took)
	}

	// another session gets the answer to unknown selections and ends nothing
	for _, sid := range []session.ID{sidP2, sidQ, sidAnon, ""} {
		if got, _ := watch(sid, 0, all[1:3]...); got != "ended ended" {
			t.Errorf("session %q: got %q", sid, got)
		}
	}
	if got, _ := watch(sidP, 0, all[1:3]...); got != "waiting waiting" {
		t.Errorf("the selections must not notice anything, got %q", got)
	}

	if got, _ := watch(sidP, 0, slices.Repeat(all[1:2], 129)...); got != "429 <nil>" {
		t.Errorf("too many selections, got %q", got)
	}
	if got, _ := watch(sidP, 0, selection{Token: all[1].Token, Files: slices.Repeat([]string{"0"}, 401)}); got != "429 <nil>" {
		t.Errorf("too many files, got %q", got)
	}
}

func TestTransferLimits(t *testing.T) {
	t.Parallel()

	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	app := serveUploads(t, core.ImportFilesOptions{Multiple: true, OnSelect: func(files []core.SelectedFile) {
		if files[0].Name == "forgotten" {
			return
		}

		for _, file := range files {
			_ = file.Receive(&uploadRecorder{complete: func(ctx context.Context) error {
				select {
				case <-block:
				case <-ctx.Done():
				}
				return nil
			}}, core.ReceiveOptions{PartSize: 100})
		}
	}})
	w := app.open()

	t.Run("two files at once", func(t *testing.T) {
		u := w.Pick("import", slices.Repeat([]nagotest.DesktopFile{{Path: "a", Size: 200}}, 3)...)
		u.SendPart(0)
		u.SendPart(1)
		u.Status(2)
		if status := u.TrySendPart(2); status != http.StatusTooManyRequests {
			t.Fatalf("a third file must wait, got %d", status)
		}

		u.Cancel(0)
		if status := u.TrySendPart(2); status != http.StatusOK {
			t.Fatalf("now it is its turn, got %d", status)
		}
	})

	t.Run("files at once", func(t *testing.T) {
		u := w.Pick("import")
		page := slices.Repeat([]nagotest.DesktopFile{{Path: "a", Size: 1}}, 100)
		if status := u.TryAdd(append(slices.Clone(page), page[0])...); status != http.StatusTooManyRequests {
			t.Fatalf("too many files, got %d", status)
		}

		for range 4 {
			u.Add(page...)
		}

		if status := u.TryAdd(page[0]); status != http.StatusTooManyRequests {
			t.Fatalf("too many files, got %d", status)
		}
	})

	t.Run("size of a part", func(t *testing.T) {
		u := w.Pick("import", nagotest.DesktopFile{Path: "a", Size: 200})
		u.Status(0)
		for _, size := range []int{0, 1, 99, 101, 200} {
			header := http.Header{"X-Nago-Transfer": {u.Token()}, "X-Nago-File": {"0"}, "X-Nago-Offset": {"0"}}
			status, _, _, err := newBrowser(t, app.base, sidP).post(core.TransferEndpoint+"part", nil, header, make([]byte, size))
			if err != nil || status != http.StatusBadRequest {
				t.Errorf("%d bytes: got %d %v", size, status, err)
			}
		}
	})

	t.Run("undecided", func(t *testing.T) {
		u := w.Pick("import", nagotest.DesktopFile{Path: "forgotten", Size: 200})
		app.app.EndStaleTransfers(time.Now().Add(9 * time.Minute))
		if s := u.Peek(0); s.State != "waiting" {
			t.Fatalf("unexpected status: %+v", s)
		}

		app.app.EndStaleTransfers(time.Now().Add(11 * time.Minute))
		if s := u.Peek(0); s.State != "failed" || s.Title != "Die Datei wurde nicht angenommen" {
			t.Fatalf("unexpected status: %+v", s)
		}
	})

	t.Run("a longer time to decide", func(t *testing.T) {
		app := serveUploads(t, core.ImportFilesOptions{DecideWithin: 29 * time.Minute, OnSelect: func([]core.SelectedFile) {}})
		u := app.open().Pick("import", nagotest.DesktopFile{Path: "form.pdf", Size: 200})
		app.app.EndStaleTransfers(time.Now().Add(28 * time.Minute))
		if s := u.Peek(0); s.State != "waiting" {
			t.Fatalf("unexpected status: %+v", s)
		}
	})

	t.Run("selections", func(t *testing.T) {
		w := app.open()
		file := nagotest.DesktopFile{Path: "forgotten", Size: 1}
		first := w.Pick("import", file)
		for range 31 {
			w.Pick("import", file)
		}

		if status := w.NewUpload("import").TryAdd(file); status != http.StatusTooManyRequests {
			t.Fatalf("too many selections, got %d", status)
		}

		// finished ones do not count
		first.Cancel(0)
		w.Pick("import", file)
		if first.Known() {
			t.Fatal("the oldest finished one must be forgotten")
		}
	})
}

func TestTransferOfASingleFile(t *testing.T) {
	t.Parallel()

	opts, _ := receiveAll(100)
	opts.Multiple = false
	u := serveUploads(t, opts).open().Pick("import", nagotest.DesktopFile{Path: "a", Size: 1})
	if status := u.TryAdd(nagotest.DesktopFile{Path: "b", Size: 1}); status != http.StatusTooManyRequests {
		t.Fatalf("only a single file is allowed, got %d", status)
	}
}

// Whether a cancel comes too late, only the completing receiver knows.
func TestTransferCanceledWhileCompleting(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		err   error
		state string
		calls []string
	}{
		"too late": {state: "done", calls: []string{"part 1", "complete"}},
		"in time":  {err: context.Canceled, state: "failed", calls: []string{"part 1", "complete", "abort"}},
	} {
		t.Run(name, func(t *testing.T) {
			rec := &uploadRecorder{complete: func(ctx context.Context) error {
				<-ctx.Done()
				return tt.err
			}}
			u := serveUploads(t, core.ImportFilesOptions{OnSelect: func(files []core.SelectedFile) {
				_ = files[0].Receive(rec, core.ReceiveOptions{})
			}}).open().Pick("import", nagotest.DesktopFile{Path: "a", Size: 1})
			u.Status(0)

			sent := make(chan int, 1)
			go func() { sent <- u.TrySendPart(0) }()
			eventually(t, func() error {
				if s := u.Peek(0); s.State != "completing" {
					return fmt.Errorf("unexpected status: %+v", s)
				}

				return nil
			})

			u.Cancel(0)
			if status := <-sent; status != http.StatusOK {
				t.Fatalf("unexpected status %d", status)
			}

			if s := u.Status(0); s.State != tt.state || s.Title != "" {
				t.Fatalf("unexpected status: %+v", s)
			}

			rec.expect(t, tt.calls...)
		})
	}
}

func TestTransferTellsFailures(t *testing.T) {
	t.Parallel()

	broken := errors.New("s3: secret details")
	for name, tt := range map[string]struct {
		recorder *uploadRecorder
		calls    []string
		message  bool
	}{
		"of a part":     {recorder: &uploadRecorder{partErr: broken}, calls: []string{"abort"}},
		"of completing": {recorder: &uploadRecorder{complete: func(context.Context) error { return broken }}, calls: []string{"part 1", "complete", "abort"}},
		"by a panic":    {recorder: &uploadRecorder{complete: func(context.Context) error { panic("bug") }}, calls: []string{"part 1", "abort"}},
	} {
		t.Run(name, func(t *testing.T) {
			u := serveUploads(t, core.ImportFilesOptions{OnSelect: func(files []core.SelectedFile) {
				_ = files[0].Receive(tt.recorder, core.ReceiveOptions{})
			}}).open().Pick("import", nagotest.DesktopFile{Path: "a", Size: 1})
			u.Send()

			s := u.Status(0)
			if s.State != "failed" || s.Title == "" || s.Message == "" || strings.Contains(s.Title+s.Message, "secret") {
				t.Fatalf("unexpected status: %+v", s)
			}

			tt.recorder.expect(t, tt.calls...)
		})
	}
}

// After a cancel or a decision, it is too late to receive the file.
func TestTransferWithoutFolders(t *testing.T) {
	t.Parallel()

	w := serveUploads(t, core.ImportFilesOptions{Multiple: true, OnSelect: func([]core.SelectedFile) {
		t.Error("the application does not want any folder")
	}}).open()
	for _, file := range []nagotest.DesktopFile{{Path: "dir/a.txt", Size: 1}, {Path: "dir", Dir: true}} {
		if status := w.NewUpload("import").TryAdd(file); status != http.StatusBadRequest {
			t.Errorf("%s: unexpected status %d", file.Path, status)
		}
	}
}

func TestTransferDecidesOnlyOnce(t *testing.T) {
	t.Parallel()

	files := make(chan core.SelectedFile, 1)
	u := serveUploads(t, core.ImportFilesOptions{OnSelect: func(selected []core.SelectedFile) { files <- selected[0] }}).open().
		Pick("import", nagotest.DesktopFile{Path: "a", Size: 1})
	file := <-files
	u.Cancel(0)

	rec := &uploadRecorder{}
	if err := file.Receive(rec, core.ReceiveOptions{}); !errors.Is(err, core.ErrTransferEnded) {
		t.Fatalf("unexpected error: %v", err)
	}

	file.Reject(errors.New("too late"))
	if s := u.Status(0); s.State != "failed" || s.Title != "" {
		t.Fatalf("unexpected status: %+v", s)
	}

	if got := rec.got(); len(got) != 0 {
		t.Fatalf("the receiver must not be used: %q", got)
	}
}

// OnCompletion gets one file after another, which it may read several times.
func TestTransferForOnCompletion(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex
	var got []string
	running := 0
	u := serveUploads(t, core.ImportFilesOptions{Multiple: true, MaxBytes: 20 << 20, OnCompletion: func(files []core.File) {
		mutex.Lock()
		running++
		if running > 1 || len(files) != 1 {
			t.Errorf("%d completions with %d files", running, len(files))
		}
		mutex.Unlock()

		time.Sleep(5 * time.Millisecond)
		file := files[0]
		var res [2][]byte
		for i := range res {
			r, err := file.Open()
			if err != nil {
				t.Error(err)
				return
			}

			res[i], err = io.ReadAll(r)
			if err := errors.Join(err, r.Close()); err != nil {
				t.Error(err)
			}
		}

		size, _ := file.Size()
		mime, _ := file.MimeType()
		mutex.Lock()
		got = append(got, fmt.Sprintf("%s %s %d %v %x", file.Name(), mime, size, bytes.Equal(res[0], res[1]), sha256.Sum256(res[0])))
		running--
		mutex.Unlock()
	}}).open().Pick("import",
		nagotest.DesktopFile{Path: "small.txt", MimeType: "text/plain", Content: content(1000)},
		nagotest.DesktopFile{Path: "large.bin", MimeType: "x/y", Content: content(17 << 20)},
		nagotest.DesktopFile{Path: "too-large.bin", Size: 21 << 20},
	)

	u.LosePart(0, 10)
	u.LosePart(0, 10)
	u.Send()

	if s := u.Status(2); s.State != "failed" {
		t.Fatalf("unexpected status: %+v", s)
	}

	want := []string{
		fmt.Sprintf("small.txt text/plain 1000 true %x", sha256.Sum256(content(1000))),
		fmt.Sprintf("large.bin x/y %d true %x", 17<<20, sha256.Sum256(content(17<<20))),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("want %q, got %q", want, got)
	}
}

// An application can store many small files at once, because the next ones arrive, while the former ones are completing.
func TestTransferSendsTheNextFilesDuringCompletion(t *testing.T) {
	t.Parallel()

	const count = 10
	var completing sync.WaitGroup
	completing.Add(count)
	app := serveUploads(t, core.ImportFilesOptions{Multiple: true, OnSelect: core.ReceiveStreams(func(_ context.Context, _ core.SelectedFile, r io.Reader) error {
		if _, err := io.Copy(io.Discard, r); err != nil {
			return err
		}

		// returns not before all files are here
		completing.Done()
		completing.Wait()
		return nil
	})})

	files := make([]nagotest.DesktopFile, count)
	for i := range files {
		files[i] = nagotest.DesktopFile{Path: strconv.Itoa(i), Size: 5}
	}

	u := app.open().Pick("import", files...)
	for i := range files {
		for u.Peek(i).State == "waiting" {
		}

		if code := u.TrySendPart(i); code != http.StatusOK {
			t.Fatalf("the file %d is refused with %d", i, code)
		}
	}

	for i := range files {
		if s := u.Status(i); s.State != "done" {
			t.Fatalf("unexpected status: %+v", s)
		}
	}
}

// The receivers of a selection cannot occupy any amount of memory or connections.
func TestTransferLimitsTheCompletingFiles(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	app := serveUploads(t, core.ImportFilesOptions{Multiple: true, OnSelect: func(files []core.SelectedFile) {
		for _, file := range files {
			_ = file.Receive(&uploadRecorder{complete: func(context.Context) error {
				<-release
				return nil
			}}, core.ReceiveOptions{})
		}
	}})

	files := make([]nagotest.DesktopFile, 70)
	for i := range files {
		// also those without any content
		files[i] = nagotest.DesktopFile{Path: strconv.Itoa(i), Size: int64(i % 2)}
	}

	u := app.open().Pick("import", files...)
	for u.Peek(len(files)-1).State == "waiting" {
	}

	for i := range files {
		want := http.StatusOK
		if i >= 64 {
			want = http.StatusTooManyRequests
		}

		if got := u.TrySendPart(i); got != want {
			t.Fatalf("file %d: want the status %d, got %d", i, want, got)
		}
	}

	close(release)
	u.Send()
	for i := range files {
		if s := u.Status(i); s.State != "done" {
			t.Fatalf("unexpected status: %+v", s)
		}
	}
}

// Applications rely on the order and on what a form of a browser used to send.
func TestTransferForOnCompletionKeepsTheOrder(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex
	var got []string
	kept := map[string]core.File{}
	app := serveUploads(t, core.ImportFilesOptions{Multiple: true, OnCompletion: func(files []core.File) {
		mutex.Lock()
		defer mutex.Unlock()

		mime, _ := files[0].MimeType()
		got = append(got, files[0].Name()+" "+mime)
		kept[files[0].Name()] = files[0]
	}})
	app.open().Pick("import",
		nagotest.DesktopFile{Path: "1", Size: 5, MimeType: "text/plain"},
		nagotest.DesktopFile{Path: "2"},
		nagotest.DesktopFile{Path: "3", Size: 5},
		nagotest.DesktopFile{Path: "4", MimeType: "text/plain"},
		nagotest.DesktopFile{Path: "5", MimeType: "text/plain", Size: 2 << 20},
	).Send()

	mutex.Lock()
	defer mutex.Unlock()

	want := []string{"1 text/plain", "2 application/octet-stream", "3 application/octet-stream", "4 text/plain", "5 text/plain"}
	if !slices.Equal(got, want) {
		t.Fatalf("want %q, got %q", want, got)
	}

	// Nobody should keep a file, but a small one has always been readable later. A large one must not seem to be empty.
	if n, err := kept["1"].Transfer(io.Discard); n != 5 || err != nil {
		t.Fatalf("a small file: %d %v", n, err)
	}

	if _, err := kept["5"].Transfer(io.Discard); err == nil {
		t.Fatal("a large file must fail")
	}
}

// OnCompletion belongs to its window, so the user must not see a success, if there is nobody anymore, who takes the file.
func TestTransferForOnCompletionNeedsItsWindow(t *testing.T) {
	t.Parallel()

	completed := false
	app := serveUploads(t, core.ImportFilesOptions{OnCompletion: func([]core.File) { completed = true }})
	w := app.open()
	u := w.Pick("import", nagotest.DesktopFile{Path: "a", Size: 1})
	u.Status(0)

	// like a window, whose connection has been lost for more than a minute
	scope, ok := app.app.Scope(w.ScopeID())
	if !ok {
		t.Fatal("unknown window")
	}

	scope.Destroy()
	if s := u.SendPart(0); s.State != "failed" || s.Title != "Die Seite war zu lange ohne Verbindung" {
		t.Fatalf("unexpected status: %+v", s)
	}

	if completed {
		t.Fatal("OnCompletion must not be called")
	}
}

// The browser gives up a request, which the server still considers as running, and sends the part again.
func TestTransferSupersedesAStalledRequest(t *testing.T) {
	t.Parallel()

	opts, of := receiveAll(100)
	app := serveUploads(t, opts)
	u := app.open().Pick("import", nagotest.DesktopFile{Path: "a", Size: 100})
	u.Status(0)

	stalled, release := io.Pipe()
	t.Cleanup(func() { _ = release.Close() })
	header := http.Header{"X-Nago-Transfer": {u.Token()}, "X-Nago-File": {"0"}, "X-Nago-Offset": {"0"}}
	req, err := http.NewRequest(http.MethodPost, app.base+core.TransferEndpoint+"part", stalled)
	if err != nil {
		t.Fatal(err)
	}

	req.Header = header
	req.ContentLength = 100
	for _, c := range newBrowser(t, app.base, sidP).client.Jar.Cookies(req.URL) {
		req.AddCookie(c)
	}

	go func() {
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
	if _, err := release.Write(make([]byte, 10)); err != nil {
		t.Fatal(err)
	}

	eventually(t, func() error {
		if s := u.Peek(0); !s.Busy {
			return fmt.Errorf("the first request must have arrived: %+v", s)
		}

		return nil
	})

	start := time.Now()
	if status := u.TrySendPart(0); status != http.StatusOK {
		t.Fatalf("unexpected status %d", status)
	}

	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the part had to wait for %v", d)
	}

	of("a").expect(t, "lost", "part 100", "complete")
}
