// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nethost_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"go.wdy.de/nago/pkg/gostrict"
	"go.wdy.de/nago/pkg/gostrict/engine/vm"
	"go.wdy.de/nago/pkg/gostrict/lib/net/nethost"
	stdcontext "go.wdy.de/nago/pkg/gostrict/std/context"
)

// rigProgram offers each way of sending a request and reports all of its result as one text: the outcome, the status,
// the reason, the body and what the host stored, with the outcome "ok" for a success. Each function takes the context
// of its call, which the test creates, as its first argument.
const rigProgram = `package p

import (
	"go.wdy.de/nago/pkg/gostrict/lib/net"
	"go.wdy.de/nago/pkg/gostrict/std/context"
	"go.wdy.de/nago/pkg/gostrict/std/text"
)

func report(r net.Result) string {
	return "ok|" + text.FromInt(r.Status) + "||" + r.Body.Text() + "|" + r.Stored
}

func failure() string {
	f := net.LastFailure("api")
	return string(f.Outcome) + "|" + text.FromInt(f.Status) + "|" + f.Reason + "||"
}

func Send(ctx context.Context, method, path string) (string, error) {
	r, err := net.Send(ctx, "api", net.NewTextRequest(method, path, ""))
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

func Header(ctx context.Context, path, name, value string) (string, error) {
	req := net.NewTextRequest("GET", path, "")
	req.Header.Set(name, value)
	r, err := net.Send(ctx, "api", req)
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

func Query(ctx context.Context, path, key, value string) (string, error) {
	req := net.NewTextRequest("GET", path, "")
	req.Query.Set(key, value)
	r, err := net.Send(ctx, "api", req)
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

func GetForm(ctx context.Context, path, value string) (string, error) {
	req := net.NewTextRequest("GET", path, "")
	req.Parts.Append(net.Part{Name: "field", Value: value})
	r, err := net.Send(ctx, "api", req)
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

func Timed(ctx context.Context, path string, timeout int32) (string, error) {
	req := net.NewTextRequest("GET", path, "")
	req.Timeout = timeout
	r, err := net.Send(ctx, "api", req)
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

func Transfer(ctx context.Context, method, path, body, source, sink, contentType string, timeout int32) (string, error) {
	req := net.NewTextRequest(method, path, body)
	req.Source = source
	req.Sink = sink
	req.Timeout = timeout
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	r, err := net.Send(ctx, "api", req)
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

func Download(ctx context.Context, path, sink string) (string, error) {
	return Transfer(ctx, "GET", path, "", "", sink, "", 0)
}

func Upload(ctx context.Context, path, source string) (string, error) {
	return Transfer(ctx, "POST", path, "", source, "", "", 0)
}

func Form(ctx context.Context, path, value, source, fileName, mime string, timeout int32) (string, error) {
	req := net.NewTextRequest("POST", path, "")
	req.Timeout = timeout
	req.Parts.Append(net.Part{Name: "field", Value: value})
	if source != "" {
		req.Parts.Append(net.Part{Name: "file", Source: source, FileName: fileName, Mime: mime})
	}
	r, err := net.Send(ctx, "api", req)
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

func FormTyped(ctx context.Context, path, value, contentType string) (string, error) {
	req := net.NewTextRequest("POST", path, "")
	req.Header.Set("content-type", contentType)
	req.Parts.Append(net.Part{Name: "field", Value: value})
	r, err := net.Send(ctx, "api", req)
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

func OnePart(ctx context.Context, path, name, value, source, fileName, mime, body, topSource string) (string, error) {
	req := net.NewTextRequest("POST", path, body)
	req.Source = topSource
	req.Parts.Append(net.Part{Name: name, Value: value, Source: source, FileName: fileName, Mime: mime})
	r, err := net.Send(ctx, "api", req)
	if err != nil {
		return failure(), nil
	}
	return report(r), nil
}

// Err tells what the context says now: "nil" or the text of its error.
func Err(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return err.Error(), nil
	}
	return "nil", nil
}

// sent sends a request over api and tells "+" for a success and "-" for an error.
func sent(ctx context.Context, path string) string {
	if _, err := net.Send(ctx, "api", net.NewTextRequest("GET", path, "")); err != nil {
		return "-"
	}
	return "+"
}

// Twice sends two requests over api and reports after each whether it succeeded and the last failure of api, and then
// the last failure of another connection.
func Twice(ctx context.Context, first, second string) (string, error) {
	x := sent(ctx, first)
	a := net.LastFailure("api")
	y := sent(ctx, second)
	b := net.LastFailure("api")
	c := net.LastFailure("other")
	return x + string(a.Outcome) + "/" + text.FromInt(a.Status) + " " + y + string(b.Outcome) + "/" + text.FromInt(b.Status) + " " + string(c.Outcome) + "/" + text.FromInt(c.Status), nil
}

// Before reports the last failure of api before any request of this call.
func Before(ctx context.Context) (string, error) {
	f := net.LastFailure("api")
	if err := ctx.Err(); err != nil {
		return "ended", nil
	}
	return string(f.Outcome) + "/" + text.FromInt(f.Status), nil
}
`

var rigBundle = sync.OnceValues(func() (*gostrict.Bundle, error) {
	prog, err := gostrict.LoadModules("llm.local/p", gostrict.Module{Path: "llm.local/p", FS: fstest.MapFS{"p.go": {Data: []byte(rigProgram)}}})
	if err != nil {
		return nil, err
	}
	if diags := gostrict.Check(prog); len(diags) > 0 {
		return nil, errors.New(diags.Text())
	}
	b, diags := gostrict.Emit(prog)
	if len(diags) > 0 {
		return nil, errors.New(diags.Text())
	}
	return b, nil
})

// rigConfig describes the host of a test. Everything but the url is optional.
type rigConfig struct {
	engine  gostrict.Engine
	opts    nethost.Options
	url     string
	conn    func(*nethost.Connection)
	resolve nethost.Resolver
	streams nethost.Streams
	// failures keeps the failures of net.LastFailure; nil keeps them in the functions of the instance.
	failures nethost.Failures
}

// rig is a host with a pool of instances, which records all observations and ends.
type rig struct {
	t    *testing.T
	host *nethost.Host
	pool *gostrict.Pool
	ends chan string

	mu           sync.Mutex
	observations []nethost.Observation
	seenAtReturn []int
}

func newRig(t *testing.T, cfg rigConfig) *rig {
	t.Helper()
	if cfg.engine == nil {
		cfg.engine = &vm.Engine{}
	}
	base, err := url.Parse(cfg.url + "/api")
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, ends: make(chan string, 1024), host: nethost.New(t.Context(), cfg.opts)}
	if cfg.resolve == nil {
		cfg.resolve = func(string) (nethost.Connection, error) {
			c := nethost.Connection{BaseURL: base, Secrets: []string{token}}
			if cfg.conn != nil {
				cfg.conn(&c)
			}
			return c, nil
		}
	}
	bundle, err := rigBundle()
	if err != nil {
		t.Fatal(err)
	}
	r.pool, err = gostrict.NewPoolFunc(t.Context(), cfg.engine, bundle, 4, func(*gostrict.Slot) gostrict.Funcs {
		b := nethost.Binding{
			Resolve:  cfg.resolve,
			Streams:  cfg.streams,
			Failures: cfg.failures,
			Observe: func(o nethost.Observation) {
				r.mu.Lock()
				defer r.mu.Unlock()
				r.observations = append(r.observations, o)
			},
		}
		return withContext(r.host.Funcs(b))
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.pool.Close() })
	return r
}

// call calls a function of the program with a context of the program, which ends with ctx, and returns its result.
// The instance runs with the context of the test, so that the end of ctx only reaches the program through its context.
func (r *rig) call(ctx context.Context, name string, args ...any) ([]any, error) {
	res, err := r.pool.Call(r.t.Context(), name, append([]any{stdcontext.New(ctx).HostRef()}, args...)...)
	if err == nil {
		r.mu.Lock()
		r.seenAtReturn = append(r.seenAtReturn, len(r.observations))
		r.mu.Unlock()
	}
	return res, err
}

// send calls a function of the program on another goroutine, because net.Send waits, and its result reaches end.
func (r *rig) send(name string, args ...any) { r.sendCtx(r.t.Context(), name, args...) }

// sendCtx is send with the context ctx of the program.
func (r *rig) sendCtx(ctx context.Context, name string, args ...any) {
	go func() {
		res, err := r.call(ctx, name, args...)
		if err != nil {
			r.ends <- "engine: " + err.Error()
			return
		}
		r.ends <- res[0].(string)
	}()
}

func (r *rig) end() string {
	r.t.Helper()
	select {
	case s := <-r.ends:
		return s
	case <-time.After(20 * time.Second):
		r.t.Fatal("the request did not end")
		return ""
	}
}

func (r *rig) observed() []nethost.Observation {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]nethost.Observation(nil), r.observations...)
}

func (r *rig) returns() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.seenAtReturn)
}

// waitOpen waits until the host counts n open requests, which it frees after the end of a request.
func (r *rig) waitOpen(n int64) {
	r.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for r.host.OpenRequests() != n {
		if time.Now().After(deadline) {
			r.t.Fatalf("open requests: got %d, want %d", r.host.OpenRequests(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// arrive waits for a signal of the server, e.g. that a request has arrived.
func arrive(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(20 * time.Second):
		t.Fatal("the request did not reach the server")
	}
}

// withContext adds the functions of std/context to the functions of the host.
func withContext(f gostrict.Funcs) gostrict.Funcs {
	maps.Copy(f, stdcontext.Host())
	return f
}

// matchEnd compares an end with want, which may end with * for any rest, e.g. the reason of a rejected request,
// whose text the host chooses.
func matchEnd(got, want string) bool {
	if rest, ok := strings.CutSuffix(want, "*"); ok {
		return strings.HasPrefix(got, rest)
	}
	return got == want
}

// memSink keeps its content in memory and records how it ended.
type memSink struct {
	mu          sync.Mutex
	data        bytes.Buffer
	writeErr    error
	shortWrite  bool
	commitErr   error
	stored      string
	commits     int
	aborts      int
	contentType string
	onWrite     func()
	onCommit    func()
}

func (s *memSink) Write(p []byte) (int, error) {
	if s.onWrite != nil {
		s.onWrite()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	if s.shortWrite {
		return len(p) - 1, nil
	}
	return s.data.Write(p)
}

func (s *memSink) Commit(contentType string) (string, error) {
	if s.onCommit != nil {
		s.onCommit()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.contentType = contentType
	if s.commitErr != nil {
		return "", s.commitErr
	}
	s.commits++
	return s.stored, nil
}

func (s *memSink) Abort() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aborts++
}

func (s *memSink) state() (commits, aborts int, content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commits, s.aborts, s.data.String()
}

// fakeStreams finds sources and sinks by name.
type fakeStreams struct {
	sources map[string]nethost.Source
	sinks   map[string]nethost.Sink
	err     error
}

func (s *fakeStreams) Source(name string) (nethost.Source, error) {
	if s.err != nil {
		return nethost.Source{}, s.err
	}
	src, ok := s.sources[name]
	if !ok {
		return nethost.Source{}, errors.New("unknown source " + name)
	}
	return src, nil
}

func (s *fakeStreams) Sink(name string) (nethost.Sink, error) {
	if s.err != nil {
		return nil, s.err
	}
	sink, ok := s.sinks[name]
	if !ok {
		return nil, errors.New("unknown sink " + name)
	}
	return sink, nil
}

// textSource is a source with the text. opens counts how often it was opened.
func textSource(text string, size int64, mime, name string, opens *atomic.Int32) nethost.Source {
	return nethost.Source{Size: size, Mime: mime, Name: name, Open: func() (io.ReadCloser, error) {
		if opens != nil {
			opens.Add(1)
		}
		return io.NopCloser(strings.NewReader(text)), nil
	}}
}

// countingHandler counts the requests of the wrapped handler.
func countingHandler(n *atomic.Int32, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		h(w, r)
	}
}
