// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package nethost implements package lib/net for a host in Go. The credentials of a connection stay here: they never
// enter an instance, so neither a program nor its logs or results can see them.
package nethost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"go.wdy.de/nago/pkg/gostrict"
	"go.wdy.de/nago/pkg/gostrict/lib/net"
	gscontext "go.wdy.de/nago/pkg/gostrict/std/context"
	"go.wdy.de/nago/pkg/gostrict/std/js"
)

// SendFunc is the full name of the function net.Send.
const SendFunc = "go.wdy.de/nago/pkg/gostrict/lib/net.Send"

// LastFailureFunc is the full name of the function net.LastFailure.
const LastFailureFunc = "go.wdy.de/nago/pkg/gostrict/lib/net.LastFailure"

// The full names of the functions, which read the values of a connection.
const (
	ValueFunc  = "go.wdy.de/nago/pkg/gostrict/lib/net.Value"
	ValuesFunc = "go.wdy.de/nago/pkg/gostrict/lib/net.Values"
)

// Connection is what the name of a connection stands for. It never reaches the program.
type Connection struct {
	// BaseURL is the address of the connection, which the path of each request extends. A request and its redirects
	// never leave its origin. It is nil for an open connection.
	BaseURL *url.URL
	// Open marks a connection without an address of its own, e.g. to read public pages of many servers: the path of each
	// of its requests is an absolute address, see [OpenAddress]. It only reads: a method other than GET and HEAD, a body
	// with at least one byte, a source and a part are refused before a connection exists, while a sink stays allowed.
	// Its redirects may lead to another origin, but only to http or https without a user, and they never carry the
	// header Referer. The rules of the networks apply to the address and to each redirect like for any connection. The
	// program chooses the address, so a host gives such a connection no credentials.
	Open bool
	// Decorate wraps the safe transport of the [Host], e.g. to set the credentials, to renew a token or to write a
	// protocol. It sees each request after the program, so the program can not overwrite what it sets. Nil adds nothing.
	Decorate func(next http.RoundTripper) http.RoundTripper
	// Secrets are the values, which must never reach the program, also if the server mirrors them.
	Secrets []string
	// Match finds the declared endpoint of a request. It gets the method, which is GET for an empty one, and the plain
	// path before its encoding, and returns the name of the endpoint for [Observation.Route] or false, if the request
	// must not be sent. Nil allows every request without a name. It runs before a connection exists and before Decorate.
	// Of an open connection it only sees a request with GET or HEAD and a valid address, as it is written.
	Match func(method, path string) (route string, ok bool)
	// PrivateOnly allows this connection only the addresses of the local machine and of private networks, e.g. to send
	// credentials without TLS. It is checked after the name was resolved and does not widen
	// [Options.AllowPrivateNetworks]: without that option such a connection reaches nothing.
	PrivateOnly bool
	// Values are the keys and values, which the program may read with net.Value. They must not contain a secret.
	Values map[string]string
	// Context stops all requests of the connection, when it ends, e.g. when the data, which they belong to, is removed.
	// Such a request ends without an [Observation] like after the end of the context of its call. Nil means, that only
	// the contexts of the call and of the [Host] stop the request.
	Context context.Context
}

// Refused is an error of a [Resolver], of [Streams] or of a [Sink], whose text the program may read, so it must not
// contain a secret. It says why, e.g. that a file is too large. Any other error stays in the logs of the host.
type Refused string

func (r Refused) Error() string { return string(r) }

// Resolver returns the connection with the exact name or an error, if the running program may not use it. It runs
// during the call of net.Send, thus in the frame of the program. The program only reads an error of type
// [Refused].
type Resolver func(name string) (Connection, error)

// Streams finds what the names of [net.Request.Source], [net.Request.Sink] and [net.Part.Source] stand for. Both run
// during the call of net.Send, thus in the frame of the program, so they may check the rights of the
// caller. The program only reads an error of type [Refused].
type Streams interface {
	Source(name string) (Source, error)
	Sink(name string) (Sink, error)
}

// Source is the content, which a request sends.
type Source struct {
	// Open returns the content from its beginning. It may run on another goroutine than the program and may run several
	// times, e.g. for a redirect, which needs the content again. Close must end a Read, which is blocked, because the
	// limits of a transfer can only end the request this way.
	Open func() (io.ReadCloser, error)
	// Size is the exact size of the content in bytes, or -1 if it is unknown. Zero is an empty content.
	Size int64
	// Mime is the type of the content or empty.
	Mime string
	// Name is the name of the file for a part of a form or empty.
	Name string
}

// Sink receives the answer of a request with a status of 2xx. The host calls Commit after the last byte or Abort, and
// Abort also after a failed Commit, so that no half written content stays behind. Write may return a [Refused] to tell
// why the answer can not be kept, e.g. that it is too large.
type Sink interface {
	io.Writer
	// Commit keeps the content and returns the text of [net.Result.Stored]. Its error ends the request as
	// [net.Unknown], because the server has already done its work.
	Commit(contentType string) (stored string, err error)
	// Abort discards the content.
	Abort()
}

// Class tells what an [Observation] has seen. It is never zero.
type Class int

const (
	// Answered means, that the server has answered. An answer, which the host could not keep, is answered as well.
	Answered Class = iota + 1
	// Network means, that no answer has arrived completely: the server can not be reached, the time ended or the
	// connection was lost, also after the status.
	Network
	// NotSent means, that the request ended before it was sent, or that its own content could not be read.
	NotSent
)

// Observation describes the end of a request. It contains no value of the path, no header and no content.
type Observation struct {
	// Connection is the name of the connection.
	Connection string
	// Method is the method after its default or empty, if it is not one of the allowed methods.
	Method string
	// Route is the result of [Connection.Match], or empty without one.
	Route string
	// Class is the kind of the end.
	Class Class
	// Status is the status of the answer with [Answered] and otherwise 0.
	Status int32
	// End is the time of the last read or written byte or of the abort. Duration is the time from the begin of the
	// sending until End, over all redirects, and zero, if the request was refused before.
	End      time.Time
	Duration time.Duration
}

// Options are the limits of a [Host]. A zero value means its default.
type Options struct {
	// MaxOpen limits the open requests of all programs, 256 by default.
	MaxOpen int
	// MaxBody limits the size of an answer, which reaches the program as text, in bytes, 16 MiB by default. Only a [Sink]
	// limits what it receives.
	MaxBody int64
	// DefaultTimeout is the limit of a request without one, 30 seconds by default.
	DefaultTimeout time.Duration
	// MaxTimeout is the largest limit of a request, 60 seconds by default.
	MaxTimeout time.Duration
	// StreamStall ends a transfer, which has moved no byte in any direction for this time, 5 minutes by default. A
	// transfer is a request with a source, a sink or a source in its parts, and only other requests have a timeout.
	StreamStall time.Duration
	// MaxStream limits the whole time of a transfer, 24 hours by default.
	MaxStream time.Duration
	// AllowPrivateNetworks allows the addresses of the local machine and of private networks, e.g. for a connection
	// to a server in the same network. Link-local addresses and those of cloud metadata services stay forbidden.
	AllowPrivateNetworks bool
}

func (o Options) withDefaults() Options {
	set := func(v *time.Duration, d time.Duration) {
		if *v <= 0 {
			*v = d
		}
	}
	if o.MaxOpen <= 0 {
		o.MaxOpen = 256
	}
	if o.MaxBody <= 0 {
		o.MaxBody = 16 << 20
	}
	set(&o.DefaultTimeout, 30*time.Second)
	set(&o.MaxTimeout, 60*time.Second)
	set(&o.StreamStall, 5*time.Minute)
	set(&o.MaxStream, 24*time.Hour)
	return o
}

// Binding connects the functions of an instance with its host, e.g. the slot of a pool.
type Binding struct {
	// Resolve finds the connections of the instance.
	Resolve Resolver
	// Streams finds the content and the targets of a transfer. Nil refuses each request, which names one of them.
	Streams Streams
	// Observe gets exactly one [Observation] for each request before net.Send returns, unless the request ended with
	// [Connection.Context] or by the end of the context of the [Host].
	Observe func(Observation)
	// Failures keeps the failures of net.LastFailure, e.g. in the frame of the call of the program, which runs now. Nil
	// keeps them in the functions, which [Host.Funcs] returned.
	Failures Failures
}

// Failures keeps how the last request of each connection ended, see net.LastFailure.
type Failures interface {
	// SetFailure notes how the last request of the connection ended: a zero Failure for a success.
	SetFailure(connection string, f net.Failure)
	// Failure returns what SetFailure noted last for the connection or a zero Failure.
	Failure(connection string) net.Failure
}

// failureMap is the [Failures] of a binding without its own.
type failureMap struct {
	mu sync.Mutex
	m  map[string]net.Failure
}

func (f *failureMap) SetFailure(connection string, failure net.Failure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[string]net.Failure{}
	}
	f.m[connection] = failure
}

func (f *failureMap) Failure(connection string) net.Failure {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.m[connection]
}

// Host sends the requests of the programs of an application.
type Host struct {
	ctx  context.Context
	opts Options
	// base connects by the rules of the options and internal only to local and private addresses. Both are separate
	// transports, because a connection in a pool was checked once by the rule of its creator and would otherwise serve
	// a request of the other rule.
	base     http.RoundTripper
	internal http.RoundTripper
	// open counts the requests, which are not finished yet
	open atomic.Int64
}

// New returns a host. A request ends with the context of its call, which the program passes to net.Send, and with
// the context of the host, which belongs to the application.
func New(ctx context.Context, opts Options) *Host {
	opts = opts.withDefaults()
	base := newTransport(func(ip netip.Addr) bool { return forbiddenAddress(ip, opts.AllowPrivateNetworks) })
	internal := newTransport(func(ip netip.Addr) bool { return forbiddenPrivateOnly(ip, opts.AllowPrivateNetworks) })
	context.AfterFunc(ctx, func() {
		base.CloseIdleConnections()
		internal.CloseIdleConnections()
	})
	return &Host{ctx: ctx, opts: opts, base: base, internal: internal}
}

// Funcs returns the functions of package lib/net for an instance.
func (h *Host) Funcs(b Binding) gostrict.Funcs {
	if b.Resolve == nil {
		panic("nethost: a binding needs Resolve")
	}
	if b.Failures == nil {
		b.Failures = &failureMap{}
	}
	funcs := net.Host()
	funcs[SendFunc] = func(args []any) []any { return h.send(b, args) }
	funcs[LastFailureFunc] = func(args []any) []any {
		f, err := gostrict.ToNeutral(b.Failures.Failure(args[0].(string)))
		if err != nil {
			gostrict.Abort(fmt.Errorf("net.LastFailure: %w", err))
		}
		return []any{f}
	}
	funcs[ValueFunc] = func(args []any) []any {
		v, ok := h.values(b, args[0].(string))[args[1].(string)]
		return []any{v, ok}
	}
	funcs[ValuesFunc] = func(args []any) []any {
		values := h.values(b, args[0].(string))
		keys := slices.Sorted(maps.Keys(values))
		entries := make([]any, len(keys))
		for i, k := range keys {
			entries[i] = []any{k, values[k]}
		}
		return []any{entries}
	}
	return funcs
}

// values returns the values of the connection, which the program may read, and nil, if it can not be resolved.
func (h *Host) values(b Binding, name string) map[string]string {
	conn, err := b.Resolve(name)
	if err != nil {
		var refused Refused
		if !errors.As(err, &refused) {
			slog.Error("cannot resolve the values of a connection", "connection", name, "err", err)
		}
		return nil
	}
	return conn.Values
}

// ContextOf returns the context of the host, which the neutral value of a context of package std/context refers to,
// e.g. the first argument of a function, which waits.
func ContextOf(v any) context.Context {
	ref, _ := v.(js.Ref)
	return gscontext.Unwrap(gscontext.Context{}.HostFromRef(ref).(gscontext.Context))
}

// send is net.Send: it sends the request on the goroutine of the program and returns its result, when it has ended.
func (h *Host) send(b Binding, args []any) []any {
	ctx := ContextOf(args[0])
	name := args[1].(string)
	var req net.Request
	if err := gostrict.FromNeutral(args[2], &req); err != nil {
		gostrict.Abort(fmt.Errorf("net.Send: %w", err))
	}
	res, failure := h.Send(ctx, b, name, req)
	b.Failures.SetFailure(name, failure)
	if failure.Outcome != "" {
		res = net.Result{}
	}
	v, err := gostrict.ToNeutral(res)
	if err != nil {
		gostrict.Abort(fmt.Errorf("net.Send: %w", err))
	}
	if failure.Outcome != "" {
		return []any{v, errors.New(failure.Reason)}
	}
	return []any{v, nil}
}

// Send sends the request over the connection of the binding and waits for its end, which comes at the latest with the
// end of ctx: a request, which was not sent then, fails with [net.OutcomeFailed], one, which was sent, with
// [net.OutcomeUnknown], and the reason is the text of the cause of ctx, see [context.Cause]. A context, which has
// already ended, sends nothing. The failure is zero, if the server answered with a status of 2xx; with a rejection the
// result has only the status and the headers of the answer. Send never starts more than [Options.MaxOpen] requests.
func (h *Host) Send(ctx context.Context, b Binding, name string, req net.Request) (net.Result, net.Failure) {
	h.open.Add(1)
	defer h.open.Add(-1)

	// the limits come after the connection, so that a refused request is still counted at its endpoint
	plan := h.prepare(b, name, req)
	switch {
	case plan.refused:
	case ctx.Err() != nil:
		plan.refuse(causeText(ctx))
	case int(h.open.Load()) > h.opts.MaxOpen:
		plan.refuse(reasonTooMany)
	default:
		h.attach(b, &plan)
	}

	var e ending
	switch {
	case plan.refused:
		e = ending{failure: plan.failed, class: NotSent, end: time.Now()}
	case plan.cancelled():
		plan.discardSink()
		return net.Result{}, net.Failure{Outcome: net.OutcomeFailed, Reason: reasonCancelled}
	default:
		e = h.do(ctx, &plan)
	}
	// a request, which the end of the server or of its connection has cut off, says nothing about the network; one, which
	// ended completely before, does
	if h.ctx.Err() == nil && (!plan.cancelled() || e.failure.Outcome == "") {
		observe(b, name, &plan, e)
	}
	secrets := plan.conn.Secrets
	f := e.failure
	f.Reason = scrub(f.Reason, secrets)
	return scrubResult(e.result, secrets), f
}

// causeText is the reason of a request, which the end of the context of its call has ended.
func causeText(ctx context.Context) string {
	if cause := context.Cause(ctx); cause != nil {
		return cause.Error()
	}
	return "the call has ended"
}

func observe(b Binding, name string, plan *prepared, e ending) {
	if b.Observe == nil {
		return
	}
	defer func() {
		if v := recover(); v != nil {
			slog.Error("the observation of a request has failed", "connection", name, "panic", v)
		}
	}()
	b.Observe(Observation{
		Connection: name, Method: plan.method, Route: plan.route,
		Class: e.class, Status: e.status, End: e.end, Duration: e.duration,
	})
}
