// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/pkg/xhttp"
)

// sse renders events, each given by its data, as the API streams them.
func sse(t *testing.T, events ...string) string {
	t.Helper()
	var sb strings.Builder
	for _, data := range events {
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(data), &head); err != nil {
			t.Fatalf("invalid event %s: %v", data, err)
		}
		sb.WriteString("event: " + head.Type + "\ndata: " + data + "\n\n")
	}
	return sb.String()
}

// clientAt returns a client, which speaks to the handler on the loopback interface.
func clientAt(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	c := NewClient("token", "", 0, false)
	c.base = srv.URL + "/"
	return c
}

// streaming answers every request with the body as a stream of events.
func streaming(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}
}

// completeAnswer is an answer with every kind of block, the way the API sends it without streaming. The events of
// completeEvents are the same answer as a stream.
const completeAnswer = `{
  "id": "msg_1", "type": "message", "role": "assistant", "model": "claude-test",
  "content": [
    {"type": "thinking", "thinking": "Let me <look> it up.", "signature": "EqQBCgIYAhIM"},
    {"type": "redacted_thinking", "data": "EmwKAhgBEgy3va3pzix"},
    {"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search", "input": {"query": "shannon"}, "caller": {"type": "direct"}},
    {"type": "web_search_tool_result", "tool_use_id": "srvtoolu_1", "content": [
      {"type": "web_search_result", "url": "https://example.com/?a=1&b=2", "title": "Shannon", "encrypted_content": "EqgfCioIARgB", "page_age": null}
    ]},
    {"type": "text", "text": "Shannon was born in 1916.", "citations": [
      {"type": "web_search_result_location", "url": "https://example.com/?a=1&b=2", "title": "Shannon", "encrypted_index": "Eo8B", "cited_text": "born 1916"},
      {"type": "web_search_result_location", "url": "https://example.com/2", "title": "Claude", "encrypted_index": "Eo8C", "cited_text": "in Petoskey"}
    ]},
    {"type": "text", "text": "I'll note ümläute 🙂 and \"quotes\"."},
    {"type": "tool_use", "id": "toolu_1", "name": "note", "input": {"year": 1916, "tags": ["a", "b"]}},
    {"type": "tool_use", "id": "toolu_2", "name": "now", "input": {}}
  ],
  "stop_reason": "tool_use",
  "usage": {"input_tokens": 2679, "output_tokens": 510, "cache_creation_input_tokens": 7, "cache_read_input_tokens": 11,
    "server_tool_use": {"web_search_requests": 1, "web_fetch_requests": 2}}
}`

var completeEvents = []string{
	`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-test","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":2679,"cache_creation_input_tokens":7,"cache_read_input_tokens":3,"output_tokens":1}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
	`{"type":"ping"}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me <look>"}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":" it up."}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"EqQBCgIYAhIM"}}`,
	`{"type":"content_block_stop","index":0}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"EmwKAhgBEgy3va3pzix"}}`,
	`{"type":"content_block_stop","index":1}`,
	`{"type":"content_block_start","index":2,"content_block":{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{},"caller":{"type":"direct"}}}`,
	`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":""}}`,
	`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"query\": \"sha"}}`,
	`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"nnon\"}"}}`,
	`{"type":"content_block_stop","index":2}`,
	`{"type":"content_block_start","index":3,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","url":"https://example.com/?a=1&b=2","title":"Shannon","encrypted_content":"EqgfCioIARgB","page_age":null}]}}`,
	`{"type":"content_block_stop","index":3}`,
	`{"type":"some_future_event","delta":"of another shape","index":"x"}`,
	`{"type":"content_block_start","index":4,"content_block":{"type":"text","text":"","citations":[]}}`,
	`{"type":"content_block_delta","index":4,"delta":{"type":"citations_delta","citation":{"type":"web_search_result_location","url":"https://example.com/?a=1&b=2","title":"Shannon","encrypted_index":"Eo8B","cited_text":"born 1916"}}}`,
	`{"type":"content_block_delta","index":4,"delta":{"type":"text_delta","text":"Shannon was "}}`,
	// the next block starts before this one ends, deltas belong to a block by their index
	`{"type":"content_block_start","index":5,"content_block":{"type":"text","text":""}}`,
	`{"type":"content_block_delta","index":5,"delta":{"type":"text_delta","text":"I'll note ümläute 🙂"}}`,
	`{"type":"content_block_delta","index":4,"delta":{"type":"citations_delta","citation":{"type":"web_search_result_location","url":"https://example.com/2","title":"Claude","encrypted_index":"Eo8C","cited_text":"in Petoskey"}}}`,
	`{"type":"content_block_delta","index":4,"delta":{"type":"text_delta","text":"born in 1916."}}`,
	`{"type":"content_block_stop","index":4}`,
	`{"type":"content_block_delta","index":5,"delta":{"type":"some_future_delta","text":"ignored"}}`,
	`{"type":"content_block_delta","index":5,"delta":{"type":"text_delta","text":" and \"quotes\"."}}`,
	`{"type":"content_block_stop","index":5}`,
	`{"type":"content_block_start","index":6,"content_block":{"type":"tool_use","id":"toolu_1","name":"note","input":{}}}`,
	`{"type":"content_block_delta","index":6,"delta":{"type":"input_json_delta","partial_json":"{\"year\": 19"}}`,
	`{"type":"content_block_delta","index":6,"delta":{"type":"input_json_delta","partial_json":"16, \"tags\": [\"a\", \"b\"]}"}}`,
	`{"type":"content_block_stop","index":6}`,
	`{"type":"content_block_start","index":7,"content_block":{"type":"tool_use","id":"toolu_2","name":"now","input":{}}}`,
	`{"type":"content_block_stop","index":7}`,
	`{"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"cache_read_input_tokens":11,"output_tokens":510,"server_tool_use":{"web_search_requests":1,"web_fetch_requests":2}}}`,
	`{"type":"message_stop"}`,
}

// A streamed answer is the very same as the one without streaming, for this client and once it is sent back.
func TestStreamedAnswerEqualsTheCompleteOne(t *testing.T) {
	var want apiResponse
	if err := json.Unmarshal([]byte(completeAnswer), &want); err != nil {
		t.Fatal(err)
	}

	stream := sse(t, completeEvents...)
	for name, body := range map[string]string{
		"stream":              stream,
		"windows line breaks": strings.ReplaceAll(stream, "\n", "\r\n"),
		"comments":            ": keep-alive\n\n" + strings.ReplaceAll(stream, "\n\n", "\n\n: keep-alive\n\n"),
		// a gateway may ignore the request to stream
		"plain JSON": "\n " + completeAnswer,
	} {
		t.Run(name, func(t *testing.T) {
			var sent string
			c := clientAt(t, func(w http.ResponseWriter, r *http.Request) {
				buf, _ := io.ReadAll(r.Body)
				sent = string(buf)
				streaming(body)(w, r)
			})

			got, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(sent, `"stream":true`) {
				t.Fatalf("the answer must be requested as a stream: %s", sent)
			}

			gotContent, _ := json.Marshal(got.Content)
			wantContent, _ := json.Marshal(want.Content)
			if !jsonEqual(t, gotContent, wantContent) {
				t.Fatalf("the content differs:\ngot  %s\nwant %s", gotContent, wantContent)
			}

			// the raw documents are compared above, regardless of the order of their keys
			withoutRaw := func(resp apiResponse) apiResponse {
				resp.Content = append([]apiContent(nil), resp.Content...)
				for i := range resp.Content {
					resp.Content[i].Raw, resp.Content[i].Input, resp.Content[i].Citations = nil, nil, nil
				}
				return resp
			}
			if got, want := withoutRaw(got), withoutRaw(want); !reflect.DeepEqual(got, want) {
				t.Fatalf("the answer differs:\ngot  %+v\nwant %+v", got, want)
			}
		})
	}
}

// A stream which does not reach its last event is never an answer, whatever arrived before.
func TestIncompleteStreamIsAnError(t *testing.T) {
	for n := range len(completeEvents) {
		c := clientAt(t, streaming(sse(t, completeEvents[:n]...)))
		resp, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1})
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("after %d events: expected an unexpected end, got %v", n, err)
		}
		if !reflect.DeepEqual(resp, apiResponse{}) {
			t.Fatalf("after %d events: an error must not come with a part of the answer: %+v", n, resp)
		}
	}

	for name, events := range map[string][]string{
		"missing block": {
			`{"type":"message_start","message":{"usage":{}}}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":"b"}}`,
			`{"type":"message_stop"}`,
		},
		"delta without its block": {
			`{"type":"message_start","message":{"usage":{}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"b"}}`,
			`{"type":"message_stop"}`,
		},
		"broken input of a call": {
			`{"type":"message_start","message":{"usage":{}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t","name":"delete","input":{}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"id\": \"1"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := clientAt(t, streaming(sse(t, events...)))
			if resp, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1}); err == nil {
				t.Fatalf("expected an error, got %+v", resp)
			}
		})
	}
}

// An answer which ran out of tokens within a tool call still arrives, so that the loop can repeat it with more.
func TestCallCutByMaxTokens(t *testing.T) {
	c := clientAt(t, streaming(sse(t,
		`{"type":"message_start","message":{"id":"msg","usage":{"input_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t","name":"write","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"text\": \"Once upo"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":64000}}`,
		`{"type":"message_stop"}`,
	)))

	resp, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 64000})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != "max_tokens" || resp.Usage.OutputTokens != 64000 || len(resp.Content) != 1 || string(resp.Content[0].Input) != "{}" {
		t.Fatalf("unexpected answer %+v", resp)
	}
	if _, err := json.Marshal(fromAPIResponse(resp).Message); err != nil {
		t.Fatalf("the message must survive the persistence: %v", err)
	}
}

// An error event after the status 200 is the same error as the status of its type.
func TestErrorEventIsTyped(t *testing.T) {
	start := `{"type":"message_start","message":{"id":"msg","usage":{"input_tokens":1}}}`
	event := func(typ, msg string) string {
		return `{"type":"error","error":{"type":"` + typ + `","message":"` + msg + `"}}`
	}

	for name, events := range map[string][]string{"first": nil, "later": {start}} {
		t.Run(name, func(t *testing.T) {
			call := func(ev string) error {
				var requests atomic.Int32
				c := clientAt(t, func(w http.ResponseWriter, r *http.Request) {
					requests.Add(1)
					streaming(sse(t, append(append([]string(nil), events...), ev)...))(w, r)
				})
				_, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1})
				if n := requests.Load(); n != 1 {
					t.Fatalf("an error of the API must not be retried here, got %d requests", n)
				}
				return err
			}

			if err := call(event("rate_limit_error", "slow down")); !errors.Is(err, provider.TooManyRequests) {
				t.Fatalf("expected the rate limit, got %v", err)
			}

			var cwe completion.ContextWindowError
			if err := call(event("invalid_request_error", "prompt is too long: 215534 tokens > 200000 maximum")); !errors.As(err, &cwe) || cwe.Limit != 200000 {
				t.Fatalf("expected the context window, got %v", err)
			}

			for typ, status := range map[string]int{"overloaded_error": 529, "api_error": 500, "unknown_error": 500} {
				var statusErr xhttp.UnexpectedStatusCodeError
				if err := call(event(typ, "no")); !errors.As(err, &statusErr) || statusErr.StatusCode != status || !strings.Contains(err.Error(), typ) {
					t.Fatalf("%s: expected the status %d, got %v", typ, status, err)
				}
			}
		})
	}
}

// What a model refuses is adjusted, also if a gateway tells it by an event.
func TestErrorEventIsAdjusted(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			streaming(sse(t, `{"type":"error","error":{"type":"invalid_request_error","message":"adaptive thinking is not supported on this model"}}`))(w, r)
			return
		}
		streaming(sse(t, completeEvents...))(w, r)
	}))
	t.Cleanup(srv.Close)

	p := NewProviderAt("test", Settings{}, Endpoint{BaseURL: srv.URL + "/v1/"}).(*anthropicProvider)
	res, err := p.completions.Complete(context.Background(), nil, completion.Options{Model: "m", Messages: []completion.Message{
		{Role: completion.User, Content: []completion.Content{completion.Text{Text: "hi"}}},
	}})
	if err != nil || requests.Load() != 2 || res.StopReason != completion.StopToolUse {
		t.Fatalf("expected the adjusted request to succeed, got %v after %d requests", err, requests.Load())
	}
}

// Something which is no answer at all, e.g. the page of a proxy, is shown in the error.
func TestForeignBodyIsShown(t *testing.T) {
	c := clientAt(t, streaming("<html><body>Please sign in</body></html>"))
	_, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1})
	if err == nil || !strings.Contains(err.Error(), "Please sign in") {
		t.Fatalf("expected the page within the error, got %v", err)
	}
}

// drop sends the events and cuts the connection without a proper end of the response.
func drop(w http.ResponseWriter, events string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, events)
	w.(http.Flusher).Flush()
	panic(http.ErrAbortHandler)
}

// A lost connection is retried until the first event arrived. Afterwards the model is already at work.
func TestLostConnectionIsRetriedBeforeTheFirstEvent(t *testing.T) {
	for name, tc := range map[string]struct {
		before   string // what arrives before the connection is lost
		lost     int32  // how many connections are lost
		requests int32
		fails    bool
	}{
		"before the first event": {lost: 2, requests: 3},
		"within the first event": {before: `event: message_start` + "\n" + `data: {"type":"message_st`, lost: 1, requests: 2},
		"always":                 {lost: 100, requests: 3, fails: true},
		"after the first event":  {before: sse(t, completeEvents[0]), lost: 1, requests: 1, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			c := clientAt(t, func(w http.ResponseWriter, r *http.Request) {
				if requests.Add(1) <= tc.lost {
					drop(w, tc.before)
				}
				streaming(sse(t, completeEvents...))(w, r)
			})

			resp, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1})
			if (err != nil) != tc.fails || requests.Load() != tc.requests {
				t.Fatalf("got %v after %d requests", err, requests.Load())
			}
			if !tc.fails && len(resp.Content) != 8 {
				t.Fatalf("unexpected answer %+v", resp)
			}
		})
	}

	t.Run("503", func(t *testing.T) {
		var requests atomic.Int32
		c := clientAt(t, func(w http.ResponseWriter, r *http.Request) {
			if requests.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			streaming(sse(t, completeEvents...))(w, r)
		})
		if _, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1}); err != nil || requests.Load() != 2 {
			t.Fatalf("got %v after %d requests", err, requests.Load())
		}
	})
}

// slowly sends the events one by one with a pause in between, until the client gives up.
func slowly(t *testing.T, pause time.Duration, events []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range events {
			_, _ = io.WriteString(w, sse(t, ev))
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(pause):
			}
		}
	}
}

func TestLimitsOfAnAnswer(t *testing.T) {
	const pause = 20 * time.Millisecond
	pings := make([]string, 1000)
	for i := range pings {
		pings[i] = `{"type":"ping"}`
	}

	for name, tc := range map[string]struct {
		handler     http.HandlerFunc
		idle, total time.Duration
		fails       string
	}{
		// it takes longer than the silence allowed and than the timeouts of the client and its http client
		"long but alive":      {handler: slowly(t, pause, completeEvents), idle: 10 * pause, total: time.Minute},
		"silent":              {handler: slowly(t, time.Minute, completeEvents), idle: 5 * pause, total: time.Minute, fails: "nothing of the answer arrived"},
		"never answered":      {handler: func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body); <-r.Context().Done() }, idle: 5 * pause, total: time.Minute, fails: "did not answer"},
		"alive but endless":   {handler: slowly(t, pause, pings), idle: time.Minute, total: 10 * pause, fails: "took longer than"},
		"limits not reached":  {handler: streaming(sse(t, completeEvents...)), idle: time.Minute, total: time.Minute},
		"limits of the stock": {handler: streaming(sse(t, completeEvents...)), idle: streamIdleTimeout, total: streamTotalTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			for kind, call := range map[string]func(c *Client) error{
				"message": func(c *Client) error {
					_, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1})
					return err
				},
				"stream": func(c *Client) error {
					return c.CreateMessageStream(context.Background(), apiRequest{Model: "m", MaxTokens: 1}, func(string, []byte) error { return nil })
				},
			} {
				c := clientAt(t, tc.handler)
				c.c = &http.Client{Timeout: 5 * pause}
				c.timeout = 5 * pause
				c.idle, c.total = tc.idle, tc.total

				start := time.Now()
				err := call(c)
				if d := time.Since(start); d > 10*time.Second {
					t.Fatalf("%s: the call took %s", kind, d)
				}

				if tc.fails == "" {
					if err != nil {
						t.Fatalf("%s: %v", kind, err)
					}
					continue
				}
				if err == nil || !strings.Contains(err.Error(), tc.fails) || !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("%s: expected %q, got %v", kind, tc.fails, err)
				}
				if c.c.Timeout != 5*pause {
					t.Fatalf("%s: the http client of the caller has been changed", kind)
				}
			}
		})
	}
}

// Cancelling aborts an answer, which is already arriving.
func TestCancelWhileTheAnswerArrives(t *testing.T) {
	c := clientAt(t, slowly(t, time.Minute, completeEvents))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)

	start := time.Now()
	_, err := c.CreateMessage(ctx, apiRequest{Model: "m", MaxTokens: 1})
	if !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("cancelling took %s", d)
	}
}

// The answer is complete with its last event, the connection need not end with it.
func TestAnswerEndsWithItsLastEvent(t *testing.T) {
	c := clientAt(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		streaming(sse(t, completeEvents...))(w, r)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})

	start := time.Now()
	if _, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the answer arrived after %s", d)
	}
}

// A page or PDF a server tool fetched arrives within one event, which may be large.
func TestLargeEvent(t *testing.T) {
	data := strings.Repeat("QUJD", 5*1024*1024) // 20 MiB
	c := clientAt(t, streaming(sse(t,
		`{"type":"message_start","message":{"id":"msg","usage":{"input_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"web_fetch_tool_result","tool_use_id":"s","content":{"type":"web_fetch_result","data":"`+data+`"}}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
		`{"type":"message_stop"}`,
	)))

	resp, err := c.CreateMessage(context.Background(), apiRequest{Model: "m", MaxTokens: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Content) != 1 || len(resp.Content[0].Raw) < len(data) {
		t.Fatal("the result of the server tool got lost")
	}
}

func TestAnswerBeyondTheLimit(t *testing.T) {
	_, err := io.ReadAll(&limitedAnswer{r: strings.NewReader("0123456789"), limit: 5})
	if err == nil || !strings.Contains(err.Error(), "limit of 5 bytes") {
		t.Fatalf("expected the limit, got %v", err)
	}
	if _, err := io.ReadAll(&limitedAnswer{r: strings.NewReader("01234"), limit: 5}); err != nil {
		t.Fatal(err)
	}
}
