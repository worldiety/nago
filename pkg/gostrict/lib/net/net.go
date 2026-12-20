// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package net sends HTTP requests of a program on a server. A program never sees a credential: it names a connection,
// which an administrator has set up, and a path of it. The host adds the address and the credentials outside of the
// program, so a defect or an injected instruction can not send them elsewhere. A connection to a public API simply has
// no credentials. A connection may offer further values, e.g. the number of a tenant, which the program builds into a
// request, see [Value].
//
// A host may also offer an open connection, which has no address of its own and never credentials, e.g. to read the
// pages of a sitemap on many servers. The path of each of its requests is then an absolute address, which the program
// chooses, e.g. "https://example.com/sitemap.xml", and it only reads: GET and HEAD without content, while
// [Request.Sink] stays allowed. Its redirects may lead to another server.
//
// Send waits for the end of the request and returns its result with a nil error, if the server answered with a status of
// 2xx, and otherwise a zero result and an error with the reason, e.g. "404 Not Found". The error carries how the
// request ended: [FailureOf] reads it, also after a function of the program returned the error unchanged; a new error,
// e.g. errors.New("crm: " + err.Error()), carries nothing. Send takes the context of the call, which waits, see package
// std/context: the request ends, when the context ends, and a context, which has already ended, sends nothing.
//
//	func invoke(ctx context.Context, in Input) (Output, error) {
//		r, err := net.Send(ctx, "crm", net.NewRequest("GET", "/customers/"+in.ID, bin.Empty()))
//		if err != nil {
//			if f, ok := net.FailureOf(err); ok && f.Outcome == net.OutcomeRejected {
//				return Output{}, errors.New("unknown customer")
//			}
//			return Output{}, err
//		}
//		return Output{Name: r.Body.Text()}, nil
//	}
//
// Large content does not enter the program. A host may name it: [Request.Source] sends what a name stands for,
// [Request.Parts] sends a form with such files and [Request.Sink] writes an answer with a status of 2xx there, so that
// the program only sees [Result.Stored]. A request with one of them is a transfer: instead of [Request.Timeout] it ends
// when no byte moved for a while or after a very long time, and only the host knows both limits.
//
//gostrict:header
package net

import (
	"go.wdy.de/nago/pkg/gostrict/std/bin"
	"go.wdy.de/nago/pkg/gostrict/std/context"
	"go.wdy.de/nago/pkg/gostrict/std/dict"
	"go.wdy.de/nago/pkg/gostrict/std/list"
)

// Outcome tells, how a request failed, see [Failure].
type Outcome string

const (
	// OutcomeFailed means, that the request never reached the server, so it may safely be repeated, e.g. an unknown
	// connection, an invalid path, no connection to the server, too many open requests or a context, which had already
	// ended.
	OutcomeFailed Outcome = "failed"
	// OutcomeRejected means, that the server answered with a status other than 2xx, see [Failure.Status].
	OutcomeRejected Outcome = "rejected"
	// OutcomeUnknown means, that the request ended after it was sent without a complete answer, e.g. by the timeout or
	// the end of its context, so the server may have executed it. Do not simply repeat a request, which changes
	// something.
	OutcomeUnknown Outcome = "unknown"
)

// Request is a request of a connection, see [NewRequest].
type Request struct {
	// Method is the HTTP method: GET if empty, or HEAD, POST, PUT, PATCH or DELETE; an open connection only takes GET
	// and HEAD.
	Method string
	// Path is the path relative to the address of the connection, e.g. "/customers/17". It is a plain text, not an
	// encoded URL, and must begin with / and contain no .. and no //. Of an open connection it is an absolute address
	// with http or https, a host and no user, e.g. "https://example.com/a%2Fb?page=2", which is sent as it is written:
	// an encoding with % stays, a character, which an address must encode, is encoded, and a fragment is dropped.
	Path string
	// Query are the parameters, which the host encodes. Of an open connection they come behind the query of the
	// address, also if a key is already there.
	Query dict.Map[string, string]
	// Header are additional headers, which must not be credentials: Authorization, Cookie and Host are rejected.
	Header dict.Map[string, string]
	// Body is the content of the request, which may be binary. Use bin.FromText for a text and json.Encode(v) for
	// JSON.
	Body bin.Bytes
	// Timeout is the limit in milliseconds, 30 seconds if 0, and the host limits it. A transfer ignores it. The end of
	// the context of [Send] ends each request earlier.
	Timeout int32
	// Source names the content, which the host sends instead of Body. The name comes from the host, e.g. from a
	// function of a file store. A Body and a Source together are [Failed].
	Source string
	// Sink names, where the host writes the answer of a status of 2xx. [Result.Body] stays empty then.
	Sink string
	// Parts is a form in multipart/form-data, whose Content-Type the host sets. If there is a part, Body and Source must
	// be empty, otherwise the request is [Failed].
	Parts list.List[Part]
}

// Part is a field of a form of [Request.Parts].
type Part struct {
	// Name is the name of the field and must not be empty.
	Name string
	// Value is the text of the field. A Value and a Source together are [Failed].
	Value string
	// Source names the content of the field, like [Request.Source].
	Source string
	// FileName is the name of the file, or empty for the name, which the host knows for Source.
	FileName string
	// Mime is the type of the content, or empty for the type, which the host knows for Source.
	Mime string
}

// Result is the answer of a request with a status of 2xx.
type Result struct {
	// Status is the HTTP status.
	Status int32
	// Header are the headers of the answer.
	Header dict.Map[string, string]
	// Body is the content of the answer, which may be binary. Body.Text() returns it as text, json.Decode[T](r.Body)
	// reads JSON into T and a program reads a binary format with bin.Decode(r.Body, ...).
	Body bin.Bytes
	// Stored is what the host reports about the answer, which it wrote to [Request.Sink].
	Stored string
}

// Failure tells, how a request failed, see [FailureOf]. Its zero value has the outcome "".
type Failure struct {
	Outcome Outcome
	// Status is the HTTP status of [OutcomeRejected] and otherwise 0.
	Status int32
	// Reason explains the outcome, e.g. "404 Not Found".
	Reason string
}

// NewRequest returns a request with empty query parameters, headers and parts, which the program may set.
//
//gostrict:host
func NewRequest(method, path string, body bin.Bytes) Request {
	return Request{Method: method, Path: path, Query: dict.New[string, string](), Header: dict.New[string, string](), Body: body, Parts: list.New[Part]()}
}

// NewTextRequest returns a request like [NewRequest], whose content is the UTF-8 of the text.
//
//gostrict:host
func NewTextRequest(method, path, text string) Request {
	return NewRequest(method, path, bin.FromText(text))
}

// Send sends the request over the connection and waits for its end, see the documentation of the package. The name of
// the connection is a constant, so that a host knows the connections of a program at compile time.
//
//gostrict:host
//gostrict:const connection
//gostrict:zero
func Send(ctx context.Context, connection string, req Request) (Result, error) {
	panic("net.Send needs a host, see package nethost")
}

// FailureOf returns how the request failed, whose error [Send] returned, and true, also after the program passed the
// error on unchanged, or a zero Failure and false for any other error, also for one with the same text.
//
//gostrict:host
//gostrict:zero
func FailureOf(err error) (Failure, bool) {
	panic("net.FailureOf needs a host, see package nethost")
}

// Value returns the value of the key of the connection and true, or "" and false, if the connection does not exist or
// does not offer this key: a program never gets a value, which its administrator has marked as write-only, and none of
// the keys, which the host itself applies to each request, e.g. the address and the headers of the login. So the value
// may be built into a header, a parameter or the content of a request, but it is no secret: the program can show it.
//
//gostrict:host
//gostrict:const connection
//gostrict:zero
func Value(connection, key string) (string, bool) {
	panic("net.Value needs a host, see package nethost")
}

// Values returns all keys and values of the connection, which [Value] finds, and is empty for an unknown connection.
//
//gostrict:host
//gostrict:const connection
func Values(connection string) dict.Map[string, string] {
	panic("net.Values needs a host, see package nethost")
}
