// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package anthropic

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
)

const (
	// streamIdleTimeout aborts an answer which went silent, i.e. of which nothing arrived for so long, neither its
	// beginning nor a further event.
	streamIdleTimeout = 5 * time.Minute
	// streamTotalTimeout bounds an answer as a whole, even if events still arrive.
	streamTotalTimeout = 30 * time.Minute
)

// CreateMessageStream performs a streaming Messages API call. onEvent is invoked synchronously for every
// server-sent event (SSE) with the raw event name and the associated JSON data payload. Cancelling ctx aborts the
// request, including a response which is still streaming.
func (c *Client) CreateMessageStream(ctx context.Context, req apiRequest, onEvent func(event string, data []byte) error) error {
	return c.postMessages(ctx, req, func(body io.Reader) (begun bool, err error) {
		err = parseSSE(body, func(event string, data []byte) error {
			begun = true
			return onEvent(event, data)
		})

		return begun, err
	})
}

// postMessages requests a stream and hands its body to read, which reports whether a first event arrived. A long
// answer takes longer than any other request may, thus it is not bounded by the timeout of the client, but by
// [streamIdleTimeout] and [streamTotalTimeout].
//
// A connection lost before the first event is retried like one lost before the response, because the API sends the
// header of the response long before the model answers.
func (c *Client) postMessages(ctx context.Context, req apiRequest, read func(body io.Reader) (begun bool, err error)) error {
	req.Stream = true

	limited, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	total := time.AfterFunc(c.total, func() {
		cancel(fmt.Errorf("the answer took longer than %s: %w", c.total, context.DeadlineExceeded))
	})
	defer total.Stop()

	// the timeout of an http client includes reading the body
	streaming := *c.c
	streaming.Timeout = 0

	for attempt := 0; ; attempt++ {
		var begun, lost bool
		var readErr error

		r := c.newReq().
			Client(&streaming).
			Context(limited).
			URL("messages").
			Timeout(c.idle).
			Assert2xx(true).
			BodyJSON(req).
			Header("Accept", "text/event-stream").
			ToCloser(func(rc io.ReadCloser) {
				defer func() { _ = rc.Close() }()

				body := newStreamBody(rc, c.idle, func() {
					cancel(fmt.Errorf("nothing of the answer arrived for %s: %w", c.idle, context.DeadlineExceeded))
				})
				begun, readErr = read(body)
				lost = body.lost
			})

		if requestUsesFileSource(req) {
			// Referencing an uploaded file by id (source.type == "file") requires opting the Messages request
			// into the Files API beta; without this header the API rejects "file" as an unknown source type.
			r = r.Header("anthropic-beta", filesAPIBeta)
		}

		err := r.Post()
		if err == nil {
			err = readErr
		}

		switch {
		case err == nil:
			return nil

		case ctx.Err() != nil:
			// whatever failed, it did because the caller gave up
			if !errors.Is(err, ctx.Err()) {
				err = fmt.Errorf("%w: %w", ctx.Err(), err)
			}
			return err

		case limited.Err() != nil:
			return context.Cause(limited)

		case lost && !begun && attempt < c.retry:
			slog.Warn("the connection was lost before the model answered, retry", "try", attempt+1, "err", err)
			select {
			case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
			case <-limited.Done():
			}

		case errors.Is(err, context.DeadlineExceeded):
			return fmt.Errorf("the model did not answer within %s: %w", c.idle, err)

		default:
			return mapErr(err)
		}
	}
}

// streamBody is the body of a stream. It calls silent, if a read has to wait for too long. Only the waiting counts,
// not the time the consumer takes for what it already read.
type streamBody struct {
	r     io.Reader
	idle  time.Duration
	timer *time.Timer
	// lost is true, once reading failed other than by the end of the body
	lost bool
}

func newStreamBody(r io.Reader, idle time.Duration, silent func()) *streamBody {
	timer := time.AfterFunc(idle, silent)
	timer.Stop()

	return &streamBody{r: r, idle: idle, timer: timer}
}

func (b *streamBody) Read(p []byte) (int, error) {
	b.timer.Reset(b.idle)
	n, err := b.r.Read(p)
	b.timer.Stop()

	if err != nil && err != io.EOF {
		b.lost = true
	}

	return n, err
}

// parseSSE reads a text/event-stream and dispatches each event. It supports multi-line data fields and
// ignores comment/ping lines (prefixed with ':').
func parseSSE(r io.Reader, onEvent func(event string, data []byte) error) error {
	sc := bufio.NewScanner(r)
	// a page or PDF a server tool fetched arrives within a single event
	sc.Buffer(make([]byte, 0, 64*1024), maxResponseBytes)

	var event string
	var data []byte

	dispatch := func() error {
		if event == "" && len(data) == 0 {
			return nil
		}
		err := onEvent(event, data)
		event = ""
		data = nil
		return err
	}

	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if err := dispatch(); err != nil {
				return err
			}
		case strings.HasPrefix(line, ":"):
			// comment / keep-alive ping, ignore
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			d := strings.TrimPrefix(line[len("data:"):], " ")
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, d...)
		}
	}

	if err := sc.Err(); err != nil {
		return err
	}

	// flush a trailing event without terminating blank line
	return dispatch()
}
