// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
)

// fakeServer records the requests and answers them with handle.
type fakeServer struct {
	t      *testing.T
	mutex  sync.Mutex
	bodies []map[string]any
	handle func(w http.ResponseWriter, r *http.Request, body map[string]any)
}

func newFakeServer(t *testing.T, handle func(w http.ResponseWriter, r *http.Request, body map[string]any)) (*fakeServer, *openaiProvider) {
	t.Helper()
	fs := &fakeServer{t: t, handle: handle}
	srv := httptest.NewServer(fs)
	t.Cleanup(srv.Close)

	p := newProvider("openai-test", Settings{Token: "sk-test"}, NewClient(srv.URL+"/v1", "sk-test", 0, false))
	return fs, p
}

func (fs *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer sk-test" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var body map[string]any
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		buf, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(buf, &body)
		fs.mutex.Lock()
		fs.bodies = append(fs.bodies, body)
		fs.mutex.Unlock()
	}

	fs.handle(w, r, body)
}

func (fs *fakeServer) requests() []map[string]any {
	fs.mutex.Lock()
	defer fs.mutex.Unlock()
	return slices.Clone(fs.bodies)
}

func writeJSON(w http.ResponseWriter, status int, v string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, v)
}

const answer = `{"id":"resp_1","status":"completed","model":"gpt-5.1","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello","annotations":[]}]}],"usage":{"input_tokens":3,"output_tokens":1}}`

func hello() completion.Options {
	return completion.Options{Model: "gpt-5.1", Messages: []completion.Message{{Role: completion.User, Content: []completion.Content{completion.Text{Text: "hi"}}}}}
}

// A model, which refuses the temperature, gets the request again without it, and later requests go without it right
// away.
func TestCompleteWithoutSampling(t *testing.T) {
	fs, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if _, ok := body["temperature"]; ok {
			writeJSON(w, 400, `{"error":{"message":"Unsupported parameter: 'temperature' is not supported with this model.","type":"invalid_request_error","param":"temperature","code":"unsupported_parameter"}}`)
			return
		}
		writeJSON(w, 200, answer)
	})

	opts := hello()
	opts.Model = "gpt-4.1"
	opts.Temperature = option.Some(0.5)
	for range 2 {
		if _, err := p.completions.Complete(context.Background(), nil, opts); err != nil {
			t.Fatal(err)
		}
	}

	if n := len(fs.requests()); n != 3 {
		t.Fatalf("expected 2 requests for the first and 1 for the second completion, got %d", n)
	}
}

// A model, which refuses the effort none, gets minimal, and the organisation, which is not verified, gets no
// summaries; later requests go without them right away.
func TestCompleteAdjustsToTheModel(t *testing.T) {
	fs, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		reasoning, _ := body["reasoning"].(map[string]any)
		if reasoning["effort"] == "none" {
			writeJSON(w, 400, `{"error":{"message":"Unsupported value: 'reasoning.effort' does not support 'none' with this model. Supported values are: 'minimal', 'low', 'medium', and 'high'.","type":"invalid_request_error","param":"reasoning.effort","code":"unsupported_value"}}`)
			return
		}
		if reasoning["summary"] != nil {
			writeJSON(w, 400, `{"error":{"message":"Your organization must be verified to generate reasoning summaries.","type":"invalid_request_error","param":"reasoning.summary","code":"unsupported_value"}}`)
			return
		}
		writeJSON(w, 200, answer)
	})

	opts := hello()
	opts.Thinking = completion.ThinkingOff
	res, err := p.completions.Complete(context.Background(), nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Message.Content[0].(completion.Text).Text != "hello" || res.StopReason != completion.StopEndTurn {
		t.Fatalf("unexpected result %+v", res)
	}

	if _, err := p.completions.Complete(context.Background(), nil, opts); err != nil {
		t.Fatal(err)
	}

	reqs := fs.requests()
	if len(reqs) != 4 {
		t.Fatalf("expected 3 requests for the first and 1 for the second completion, got %d", len(reqs))
	}
	if r := reqs[3]["reasoning"].(map[string]any); reqs[3]["store"] != false || r["summary"] != nil || r["effort"] != "minimal" {
		t.Fatalf("the second completion must go without the refused options, got %v", reqs[3])
	}
	if !p.has("gpt-5.1", quirkNoEffortNone) || p.has("gpt-5.1", quirkNoReasoning) {
		t.Fatal("the model must reason, just not with the effort none")
	}
}

// A model without reasoning gets the request without the reasoning options.
func TestCompleteWithoutReasoning(t *testing.T) {
	_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if body["reasoning"] != nil {
			writeJSON(w, 400, `{"error":{"message":"Unsupported parameter: 'reasoning.summary' is not supported with this model.","type":"invalid_request_error","param":"reasoning.summary","code":"unsupported_parameter"}}`)
			return
		}
		if inc, _ := body["include"].([]any); len(inc) > 0 {
			t.Errorf("the encrypted reasoning must not be requested any more, got %v", inc)
		}
		writeJSON(w, 200, answer)
	})

	if _, err := p.completions.Complete(context.Background(), nil, hello()); err != nil {
		t.Fatal(err)
	}
	if !p.has("gpt-5.1", quirkNoReasoning) {
		t.Fatal("the model must be remembered as one without reasoning")
	}
}

// A model without web search answers without it, and the search of the history is kept readable.
func TestCompleteWithoutWebSearch(t *testing.T) {
	_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if tools, _ := body["tools"].([]any); len(tools) > 0 {
			writeJSON(w, 400, `{"error":{"message":"Tool 'web_search' is not supported with gpt-4.1-nano.","type":"invalid_request_error","param":"tools","code":null}}`)
			return
		}
		writeJSON(w, 200, answer)
	})

	opts := hello()
	opts.Model = "gpt-4.1-nano"
	opts.ServerTools = completion.WebResearchTools()
	if _, err := p.completions.Complete(context.Background(), nil, opts); err != nil {
		t.Fatal(err)
	}
	if !p.has("gpt-4.1-nano", quirkNoWebSearch) {
		t.Fatal("the model must be remembered as one without web search")
	}
}

// A service, which does not know the limit of the calls of the built-in tools or the sources of a search, gets the
// request without them.
func TestCompleteWithoutOptionalSearchFields(t *testing.T) {
	_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if body["max_tool_calls"] != nil {
			writeJSON(w, 400, `{"error":{"message":"Unrecognized request argument supplied: max_tool_calls","type":"invalid_request_error","param":"max_tool_calls","code":null}}`)
			return
		}
		if inc, _ := body["include"].([]any); slices.Contains(inc, any("web_search_call.action.sources")) {
			writeJSON(w, 400, `{"error":{"message":"Invalid value: 'web_search_call.action.sources'.","type":"invalid_request_error","param":"include[0]","code":"invalid_value"}}`)
			return
		}
		writeJSON(w, 200, answer)
	})

	opts := hello()
	opts.ServerTools = completion.WebResearchTools()
	if _, err := p.completions.Complete(context.Background(), nil, opts); err != nil {
		t.Fatal(err)
	}
	if !p.has("gpt-5.1", quirkNoMaxToolCalls) || !p.has("gpt-5.1", quirkNoSearchSources) || p.has("gpt-5.1", quirkNoWebSearch) {
		t.Fatal("the model must search without the optional fields")
	}
}

// The errors of the API become the defined errors of the completions.
func TestCompleteErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		check  func(error) bool
	}{
		{429, `{"error":{"message":"Rate limit reached","type":"requests","code":"rate_limit_exceeded"}}`, func(err error) bool { return errors.Is(err, completion.TooManyRequests) }},
		{429, `{"error":{"message":"You exceeded your current quota","type":"insufficient_quota","code":"insufficient_quota"}}`, func(err error) bool {
			var apiErr *APIError
			return !errors.Is(err, completion.TooManyRequests) && errors.As(err, &apiErr) && strings.Contains(apiErr.Message, "quota")
		}},
		{429, `{"error":{"message":"Your project reached its spend limit","type":"invalid_request_error","code":"project_spend_limit_exceeded"}}`, func(err error) bool {
			return err != nil && !errors.Is(err, completion.TooManyRequests)
		}},
		{200, `{"id":"r","status":"failed","error":{"code":"rate_limit_exceeded","message":"Please try again in 11s"},"output":[]}`, func(err error) bool { return errors.Is(err, completion.TooManyRequests) }},
		{400, `{"error":{"message":"Your input exceeds the context window of this model. Please adjust your input and try again.","type":"invalid_request_error","param":"input","code":"context_length_exceeded"}}`, func(err error) bool { return errors.Is(err, completion.ContextWindowExceeded) }},
		{200, `{"id":"r","status":"failed","error":{"code":"server_error","message":"boom"},"output":[]}`, func(err error) bool { return err != nil && strings.Contains(err.Error(), "boom") }},
	} {
		_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			writeJSON(w, tc.status, tc.body)
		})

		_, err := p.completions.Complete(context.Background(), nil, hello())
		if !tc.check(err) {
			t.Errorf("unexpected error for %s: %v", tc.body, err)
		}
	}
}

// The result is marked with the provider, so another provider gets neither its searches nor its reasoning.
func TestCompleteMarksTheResult(t *testing.T) {
	_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		writeJSON(w, 200, `{"status":"completed","model":"gpt-5.1","output":[`+
			`{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"enc"},`+
			`{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"q"}},`+
			`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi","annotations":[]}]}]}`)
	})

	res, err := p.completions.Complete(context.Background(), nil, hello())
	if err != nil {
		t.Fatal(err)
	}

	if th := res.Message.Content[0].(completion.Thinking); th.Provider != "openai-test" || th.Signature == "" {
		t.Fatalf("the reasoning must be marked, got %+v", th)
	}
	if b := res.Message.Content[1].(completion.ServerBlock); b.Provider != "openai-test" {
		t.Fatalf("the search must be marked, got %+v", b)
	}

	moved := completion.ForProvider([]completion.Message{res.Message}, "anthropic")
	if len(moved[0].Content) != 3 {
		t.Fatalf("another provider must get the summaries of the search and the text only, got %#v", moved[0].Content)
	}
}

// The stream yields the text as it arrives, the function calls once complete, and the stop reason and usage last.
func TestStream(t *testing.T) {
	_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if body["stream"] != true {
			t.Errorf("the request must stream, got %v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		events := []string{
			`{"type":"response.created","response":{"status":"in_progress"}}`,
			`{"type":"response.output_text.delta","delta":"hel"}`,
			`{"type":"response.output_text.delta","delta":"lo"}`,
			`{"type":"response.output_item.done","item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"lookup","arguments":"{}"}}`,
			`{"type":"response.completed","response":{"status":"completed","model":"gpt-5.1","output":[{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{}"},{"type":"web_search_call","id":"ws","status":"completed","action":{"type":"search"}}],"usage":{"input_tokens":5,"output_tokens":2}}}`,
		}
		for _, ev := range events {
			var head struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal([]byte(ev), &head)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", head.Type, ev)
		}
	})

	var text strings.Builder
	var calls []completion.ToolCall
	var last completion.Delta
	for d, err := range p.completions.Stream(context.Background(), nil, hello()) {
		if err != nil {
			t.Fatal(err)
		}
		text.WriteString(d.TextDelta)
		if d.ToolCall.IsSome() {
			calls = append(calls, d.ToolCall.Unwrap())
		}
		last = d
	}

	if text.String() != "hello" || len(calls) != 1 || calls[0].ID != "call_1" {
		t.Fatalf("unexpected stream: %q %+v", text.String(), calls)
	}
	if !last.Done || last.StopReason != completion.StopToolUse || last.Usage.Unwrap() != (completion.Usage{InputTokens: 5, OutputTokens: 2, WebSearches: 1}) {
		t.Fatalf("unexpected last delta %+v", last)
	}
}

// An error event of the stream, flat or nested like at Azure, and a failed response end it with the error.
func TestStreamError(t *testing.T) {
	for _, tc := range []struct {
		event string
		check func(error) bool
	}{
		{`event: error` + "\n" + `data: {"type":"error","code":"server_error","message":"boom","param":null}`, func(err error) bool { return err != nil && strings.Contains(err.Error(), "boom") }},
		{`event: error` + "\n" + `data: {"type":"error","error":{"code":"server_error","message":"nested boom"}}`, func(err error) bool { return err != nil && strings.Contains(err.Error(), "nested boom") }},
		{`event: response.failed` + "\n" + `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"Your input exceeds the context window of this model."}}}`, func(err error) bool {
			return errors.Is(err, completion.ContextWindowExceeded)
		}},
	} {
		_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, tc.event+"\n\n")
		})

		var got error
		for _, err := range p.completions.Stream(context.Background(), nil, hello()) {
			if err != nil {
				got = err
			}
		}
		if !tc.check(got) {
			t.Errorf("unexpected error for %s: %v", tc.event, got)
		}
	}
}

// The models, which cannot answer through the Responses API, are left out, and the others declare what they read.
func TestModels(t *testing.T) {
	_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		writeJSON(w, 200, `{"object":"list","data":[{"id":"text-embedding-3-small"},{"id":"gpt-5.1"},{"id":"gpt-image-1"},{"id":"whisper-1"},{"id":"o3-mini"},{"id":"gpt-4o-mini-search-preview"},{"id":"gpt-4o-mini-tts"},{"id":"omni-moderation-latest"},{"id":"gpt-5","shutdown_date":"2026-12-11"},{"id":"o3","shutdown_date":"2026-12-01"}]}`)
	})
	p.now = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) }

	var models []model.Model
	for m, err := range p.completions.Models(nil) {
		if err != nil {
			t.Fatal(err)
		}
		models = append(models, m)
	}

	if len(models) != 3 || models[0].ID != "gpt-5" || models[1].ID != "gpt-5.1" || models[2].ID != "o3-mini" {
		t.Fatalf("unexpected models %+v", models)
	}
	models = models[1:]
	if !slices.Contains(models[0].Media, file.PDF) || !slices.Contains(models[0].Media, file.DOCX) || !slices.Contains(models[0].Media, file.WEBP) {
		t.Fatalf("a model with vision must read images and documents, got %v", models[0].Media)
	}
	if models[1].Media == nil || len(models[1].Media) != 0 {
		t.Fatalf("a model without vision must read no attachment, got %v", models[1].Media)
	}
}

// The files are uploaded with their purpose, listed page by page, read, downloaded and deleted.
func TestFiles(t *testing.T) {
	var mutex sync.Mutex
	stored := map[string]string{}
	var listed []string
	_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		mutex.Lock()
		defer mutex.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/files":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
			}
			f, hdr, err := r.FormFile("file")
			if err != nil {
				t.Fatal(err)
			}
			buf, _ := io.ReadAll(f)
			if r.FormValue("purpose") != "user_data" || hdr.Filename != "offer.pdf" || hdr.Header.Get("Content-Type") != "application/pdf" {
				t.Errorf("unexpected upload %q %q %q", r.FormValue("purpose"), hdr.Filename, hdr.Header.Get("Content-Type"))
			}
			stored["file-1"] = string(buf)
			writeJSON(w, 200, `{"id":"file-1","object":"file","bytes":4,"created_at":1700000000,"filename":"offer.pdf","purpose":"user_data"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/files":
			listed = append(listed, r.URL.RawQuery)
			if r.URL.Query().Get("after") == "" {
				writeJSON(w, 200, `{"object":"list","data":[{"id":"file-1","filename":"offer.pdf","created_at":1700000000,"purpose":"user_data"}],"has_more":true}`)
			} else {
				writeJSON(w, 200, `{"object":"list","data":[{"id":"file-2","filename":"logo.png","created_at":1700000001,"purpose":"user_data"}],"has_more":false}`)
			}
		case r.Method == http.MethodGet && r.URL.Path == "/v1/files/file-1":
			writeJSON(w, 200, `{"id":"file-1","filename":"offer.pdf","created_at":1700000000,"purpose":"user_data"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/files/file-1/content":
			_, _ = io.WriteString(w, stored["file-1"])
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/files/file-1":
			if _, ok := stored["file-1"]; !ok {
				writeJSON(w, 404, `{"error":{"message":"No such File object: file-1","type":"invalid_request_error","param":"id","code":null}}`)
				return
			}
			delete(stored, "file-1")
			writeJSON(w, 200, `{"id":"file-1","object":"file","deleted":true}`)
		default:
			writeJSON(w, 404, `{"error":{"message":"No such File object","type":"invalid_request_error"}}`)
		}
	})

	var files provider.Files = p.files
	f, err := files.Put(nil, file.CreateOptions{Name: "offer.pdf", MimeType: file.PDF, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("%PDF")), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != "file-1" || f.MimeType != file.PDF || f.CreatedAt != 1700000000000 {
		t.Fatalf("unexpected file %+v", f)
	}

	var all []file.File
	for f, err := range files.All(nil) {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, f)
	}
	if len(all) != 2 || all[1].MimeType != file.PNG || !strings.Contains(listed[0], "purpose=user_data") || !strings.Contains(listed[1], "after=file-1") {
		t.Fatalf("unexpected listing %+v %v", all, listed)
	}

	if opt, err := files.FindByID(nil, "file-1"); err != nil || opt.IsNone() || opt.Unwrap().Name != "offer.pdf" {
		t.Fatalf("unexpected file %v %v", opt, err)
	}
	if opt, err := files.FindByID(nil, "file-x"); err != nil || opt.IsSome() {
		t.Fatalf("an unknown file must be none, got %v %v", opt, err)
	}

	optReader, err := files.Get(nil, "file-1")
	if err != nil || optReader.IsNone() {
		t.Fatalf("the file must be readable, got %v", err)
	}
	buf, _ := io.ReadAll(optReader.Unwrap())
	_ = optReader.Unwrap().Close()
	if string(buf) != "%PDF" {
		t.Fatalf("unexpected content %q", buf)
	}

	if err := files.Delete(nil, "file-1"); err != nil {
		t.Fatal(err)
	}
	if err := files.Delete(nil, "file-1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleting an unknown file must report it as not existing, got %v", err)
	}
}
