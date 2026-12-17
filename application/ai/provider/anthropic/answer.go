// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package anthropic

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"go.wdy.de/nago/pkg/xhttp"
)

// answer puts the events of a stream together to the very same [apiResponse] the API sends without streaming. It
// counts as an answer only once its last event arrived, thus a stream which breaks off is an error and never a
// shorter answer.
type answer struct {
	resp   apiResponse
	blocks []*answerBlock
	done   bool
}

// answerBlock is a content block while its deltas arrive. The deltas of several blocks may be interleaved.
type answerBlock struct {
	start     apiContent
	text      strings.Builder
	thinking  strings.Builder
	signature strings.Builder
	input     strings.Builder
	citations []json.RawMessage
}

// streamEvent is the union of the events of the Messages API, see
// https://platform.claude.com/docs/en/build-with-claude/streaming.
type streamEvent struct {
	Index        int             `json:"index"`
	Message      apiResponse     `json:"message"`
	ContentBlock apiContent      `json:"content_block"`
	Usage        json.RawMessage `json:"usage"`
	Delta        struct {
		Type        string          `json:"type"`
		Text        string          `json:"text"`
		Thinking    string          `json:"thinking"`
		Signature   string          `json:"signature"`
		PartialJSON string          `json:"partial_json"`
		Citation    json.RawMessage `json:"citation"`
		StopReason  string          `json:"stop_reason"`
	} `json:"delta"`
}

// read reads the body of an answer until its last event. A gateway which does not stream answers with a plain JSON
// document, which is read as well. It reports whether the answer has begun to arrive.
func (a *answer) read(body io.Reader) (begun bool, err error) {
	br := bufio.NewReader(&limitedAnswer{r: body, limit: maxStreamBytes})

	first, err := firstByte(br)
	if errors.Is(err, io.EOF) {
		return false, errBrokeOff
	}
	if err != nil {
		return false, err
	}

	if first == '{' {
		return true, a.readJSON(br)
	}

	// what arrived so far explains a body which is something else, e.g. the page of a proxy
	head, _ := br.Peek(min(br.Buffered(), 1024))
	head = append([]byte(nil), head...)

	err = parseSSE(br, func(event string, data []byte) error {
		begun = true
		if err := a.add(event, data); err != nil {
			return err
		}
		if a.done {
			return errStopStreaming
		}
		return nil
	})

	switch {
	case a.done:
		return true, nil
	case err != nil:
		return begun, err
	case !begun:
		return false, xhttp.ErrorWithBody{Cause: errors.New("the answer is neither a stream of events nor JSON"), Body: head}
	default:
		return true, errBrokeOff
	}
}

// errBrokeOff is the error of a stream, whose connection ended properly, but too early.
var errBrokeOff = fmt.Errorf("the answer broke off before its end: %w", io.ErrUnexpectedEOF)

func (a *answer) readJSON(r io.Reader) error {
	buf, err := io.ReadAll(r)
	if err != nil {
		return err
	}

	if err := json.Unmarshal(buf, &a.resp); err != nil {
		return xhttp.ErrorWithBody{Cause: fmt.Errorf("cannot decode the answer: %w", err), Body: buf}
	}

	a.done = true
	return nil
}

// add applies one event. Events and deltas of an unknown type are ignored, as the API documents for new ones.
func (a *answer) add(event string, data []byte) error {
	if len(data) == 0 {
		return nil
	}

	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return fmt.Errorf("cannot decode the event %q of the answer: %w", event, err)
	}

	typ := head.Type
	if typ == "" {
		typ = event
	}

	var ev streamEvent
	switch typ {
	case "error":
		return streamError(data)
	case "message_start", "content_block_start", "content_block_delta", "message_delta", "message_stop":
		if err := json.Unmarshal(data, &ev); err != nil {
			return fmt.Errorf("cannot decode the event %q of the answer: %w", typ, err)
		}
	}

	switch typ {
	case "message_start":
		a.resp = ev.Message
		a.blocks = nil

	case "content_block_start":
		if ev.Index != len(a.blocks) {
			return fmt.Errorf("the answer has a gap: expected the content block %d, got %d", len(a.blocks), ev.Index)
		}

		b := &answerBlock{start: ev.ContentBlock}
		b.text.WriteString(ev.ContentBlock.Text)
		b.thinking.WriteString(ev.ContentBlock.Thinking)
		b.signature.WriteString(ev.ContentBlock.Signature)
		if len(ev.ContentBlock.Citations) > 0 {
			if err := json.Unmarshal(ev.ContentBlock.Citations, &b.citations); err != nil {
				return fmt.Errorf("cannot decode the citations of the answer: %w", err)
			}
		}
		a.blocks = append(a.blocks, b)

	case "content_block_delta":
		if ev.Index < 0 || ev.Index >= len(a.blocks) {
			return fmt.Errorf("the answer has a gap: the content block %d never started", ev.Index)
		}

		b := a.blocks[ev.Index]
		switch ev.Delta.Type {
		case "text_delta":
			b.text.WriteString(ev.Delta.Text)
		case "thinking_delta":
			b.thinking.WriteString(ev.Delta.Thinking)
		case "signature_delta":
			b.signature.WriteString(ev.Delta.Signature)
		case "input_json_delta":
			b.input.WriteString(ev.Delta.PartialJSON)
		case "citations_delta":
			if len(ev.Delta.Citation) > 0 {
				b.citations = append(b.citations, ev.Delta.Citation)
			}
		}

	case "message_delta":
		if ev.Delta.StopReason != "" {
			a.resp.StopReason = ev.Delta.StopReason
		}

		// the counters are totals, and those which are missing here keep the value of message_start
		if len(ev.Usage) > 0 {
			if err := json.Unmarshal(ev.Usage, &a.resp.Usage); err != nil {
				return fmt.Errorf("cannot decode the usage of the answer: %w", err)
			}
		}

	case "message_stop":
		content := make([]apiContent, 0, len(a.blocks))
		for i, b := range a.blocks {
			c, err := b.content(a.resp.StopReason)
			if err != nil {
				return fmt.Errorf("the content block %d of the answer is invalid: %w", i, err)
			}
			content = append(content, c)
		}

		a.resp.Content = content
		a.blocks = nil
		a.done = true
	}

	return nil
}

// content returns the complete block.
func (b *answerBlock) content(stopReason string) (apiContent, error) {
	c := b.start
	input := json.RawMessage(b.input.String())
	if len(input) > 0 && !json.Valid(input) {
		// An answer which ran out of tokens is cut anywhere, also within a tool call. Such a call is never executed,
		// but the block must remain valid JSON. A call to execute must be complete.
		if stopReason == "tool_use" {
			return apiContent{}, fmt.Errorf("the input of the tool %q is no valid JSON", c.Name)
		}
		input = json.RawMessage("{}")
	}

	if isServerBlock(c.Type) {
		// the result of a server tool arrives at once, only the input of its call is streamed
		if len(input) == 0 {
			return c, nil
		}

		var fields map[string]json.RawMessage
		if err := json.Unmarshal(c.Raw, &fields); err != nil {
			return apiContent{}, err
		}

		fields["input"] = input
		raw, err := json.Marshal(fields)
		if err != nil {
			return apiContent{}, err
		}

		c.Raw = raw
		return c, nil
	}

	switch c.Type {
	case "text":
		c.Text = b.text.String()
		c.Citations = nil
		if len(b.citations) > 0 {
			raw, err := json.Marshal(b.citations)
			if err != nil {
				return apiContent{}, err
			}
			c.Citations = raw
		}
	case "thinking":
		c.Thinking = b.thinking.String()
		c.Signature = b.signature.String()
	case "tool_use":
		if len(input) > 0 {
			c.Input = input
		}
	}

	return c, nil
}

// errorStatus are the HTTP statuses of the error types, see https://platform.claude.com/docs/en/api/errors.
var errorStatus = map[string]int{
	"invalid_request_error": http.StatusBadRequest,
	"authentication_error":  http.StatusUnauthorized,
	"billing_error":         http.StatusPaymentRequired,
	"permission_error":      http.StatusForbidden,
	"not_found_error":       http.StatusNotFound,
	"request_too_large":     http.StatusRequestEntityTooLarge,
	"rate_limit_error":      http.StatusTooManyRequests,
	"timeout_error":         http.StatusGatewayTimeout,
	"overloaded_error":      529,
}

// streamError turns an error event into the error, which the same failure is without streaming. So everything that
// looks at the status, like [mapErr] or [anthropicProvider.adjust], treats both alike.
func streamError(data []byte) error {
	var ev struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &ev)

	status, ok := errorStatus[ev.Error.Type]
	if !ok {
		status = http.StatusInternalServerError
	}

	return fmt.Errorf("the answer ended with an error: %w", xhttp.UnexpectedStatusCodeError{StatusCode: status, Body: append([]byte(nil), data...)})
}

// firstByte returns the first byte which is no white space, without consuming it.
func firstByte(br *bufio.Reader) (byte, error) {
	for {
		b, err := br.ReadByte()
		if err != nil {
			return 0, err
		}

		switch b {
		case ' ', '\t', '\r', '\n':
		default:
			return b, br.UnreadByte()
		}
	}
}

// limitedAnswer fails beyond the limit, instead of ending like an [io.LimitedReader].
type limitedAnswer struct {
	r     io.Reader
	read  int64
	limit int64
}

func (l *limitedAnswer) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.read += int64(n)
	if l.read > l.limit {
		return 0, fmt.Errorf("the answer exceeds the limit of %d bytes", l.limit)
	}

	return n, err
}
