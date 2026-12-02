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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
)

const okAnswer = `{"id":"msg","type":"message","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`

// newModelServer answers like the newest models: they always think, refuse a budget, sampling options and a forced
// tool choice, and refuse a thinking block bound to another conversation.
func newModelServer(t *testing.T) (*anthropicProvider, func() []map[string]any) {
	t.Helper()
	var mutex sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(buf, &body)
		mutex.Lock()
		bodies = append(bodies, body)
		mutex.Unlock()

		refuse := func(msg string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			m, _ := json.Marshal(msg)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":` + string(m) + `}}`))
		}

		thinking, _ := body["thinking"].(map[string]any)
		toolChoice, _ := body["tool_choice"].(map[string]any)
		switch {
		case thinking["type"] == "enabled":
			refuse(`"thinking.type.enabled" is not supported for this model. Use "thinking.type.adaptive" and "output_config.effort" to control thinking behavior.`)
		case thinking["type"] == "disabled":
			refuse(`thinking.type: "disabled" is not supported for this model, which always thinks.`)
		case body["temperature"] != nil || body["top_p"] != nil:
			refuse("`temperature` is deprecated for this model.")
		case toolChoice["type"] == "any" || toolChoice["type"] == "tool":
			refuse(`tool_choice: type "tool" and "any" are not supported for this model.`)
		case strings.Contains(string(buf), `"signature":"sig-old"`):
			refuse("messages.1.content.0: Invalid `signature` in `thinking` block. The block is bound to a different conversation. Remove the block, or set `thinking.block_binding.prefix_mismatch_behavior` to \"drop_block\".")
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(okAnswer))
		}
	}))
	t.Cleanup(srv.Close)

	p := NewProviderAt("anthropic", Settings{}, Endpoint{BaseURL: srv.URL + "/v1/"}).(*anthropicProvider)
	return p, func() []map[string]any {
		mutex.Lock()
		defer mutex.Unlock()
		return bodies
	}
}

func question() []completion.Message {
	return []completion.Message{{Role: completion.User, Content: []completion.Content{completion.Text{Text: "hi"}}}}
}

// A budget becomes adaptive thinking with the effort of the budget, and the model is remembered.
func TestBudgetBecomesEffort(t *testing.T) {
	p, bodies := newModelServer(t)
	opts := completion.Options{Model: "claude-opus-5-5", Messages: question(), Thinking: completion.ThinkingBudgeted, ThinkingBudget: 32000}
	for range 2 {
		if _, err := p.completions.Complete(context.Background(), nil, opts); err != nil {
			t.Fatal(err)
		}
	}

	reqs := bodies()
	if len(reqs) != 3 {
		t.Fatalf("expected the refused request, its retry and one more request, got %d", len(reqs))
	}
	last := reqs[2]
	if last["thinking"].(map[string]any)["type"] != "adaptive" || last["output_config"].(map[string]any)["effort"] != "high" {
		t.Fatalf("a large budget must be adaptive thinking with a high effort, got %v", last)
	}
}

// Thinking turned off is explicit; a model, which always thinks, thinks with the lowest effort and gets room for its
// thinking, like a title, which asks for a few tokens only.
func TestThinkingOffForAModelWhichAlwaysThinks(t *testing.T) {
	p, bodies := newModelServer(t)
	title := completion.Options{Model: "claude-opus-5-5", Messages: question(), MaxTokens: 64}
	if _, err := p.completions.Complete(context.Background(), nil, title); err != nil {
		t.Fatal(err)
	}

	reqs := bodies()
	if len(reqs) != 2 || reqs[0]["thinking"].(map[string]any)["type"] != "disabled" {
		t.Fatalf("a cheap request must turn thinking off first, got %v", reqs)
	}
	if reqs[1]["thinking"] != nil || reqs[1]["output_config"].(map[string]any)["effort"] != "low" || reqs[1]["max_tokens"].(float64) != 64+thinkingAllowance {
		t.Fatalf("the model must think as little as it can, with room for it, got %v", reqs[1])
	}
}

// The sampling options are left out, and since Claude 4 only one of them is sent anyway.
func TestSamplingIsLeftOut(t *testing.T) {
	req, err := (&anthropicProvider{}).buildRequest(completion.Options{Model: "claude-opus-4-6", Messages: question(), Temperature: option.Some(0.2), TopP: option.Some(0.9)})
	if err != nil {
		t.Fatal(err)
	}
	if req.Temperature == nil || req.TopP != nil {
		t.Fatalf("only the temperature must be sent, got %+v %+v", req.Temperature, req.TopP)
	}

	p, bodies := newModelServer(t)
	opts := completion.Options{Model: "claude-opus-5-5", Messages: question(), TopP: option.Some(0.9)}
	for range 2 {
		if _, err := p.completions.Complete(context.Background(), nil, opts); err != nil {
			t.Fatal(err)
		}
	}

	reqs := bodies()
	if len(reqs) != 3 || reqs[2]["top_p"] != nil || reqs[2]["thinking"].(map[string]any)["type"] != "adaptive" {
		t.Fatalf("the model must think adaptively without top_p, got %v", reqs)
	}
}

// A forced tool choice becomes the choice of the model, which the system prompt tells to call the tool.
func TestForcedToolChoiceBecomesAHint(t *testing.T) {
	p, bodies := newModelServer(t)
	opts := completion.Options{
		Model:      "claude-opus-5-5",
		System:     "extract",
		Messages:   question(),
		Tools:      []completion.ToolDef{{Name: "save", Schema: json.RawMessage(`{"type":"object"}`)}},
		ToolChoice: completion.ToolChoice{Name: "save"},
	}
	if _, err := p.completions.Complete(context.Background(), nil, opts); err != nil {
		t.Fatal(err)
	}

	reqs := bodies()
	last, _ := json.Marshal(reqs[len(reqs)-1])
	if !strings.Contains(string(last), `"tool_choice":{"type":"auto"}`) || !strings.Contains(string(last), `calling the tool \"save\"`) {
		t.Fatalf("the model must choose itself and be told the tool, got %s", last)
	}
}

// Thinking, which is bound to another conversation, is left out of the request, but not forgotten: the next request
// carries the history as it is.
func TestThinkingOfAnotherConversationIsLeftOut(t *testing.T) {
	p, bodies := newModelServer(t)
	opts := completion.Options{Model: "claude-opus-5-5", Messages: []completion.Message{
		{Role: completion.User, Content: []completion.Content{completion.Text{Text: "hi"}}},
		{Role: completion.Assistant, Content: []completion.Content{completion.Thinking{Text: "hm", Signature: "sig-old"}, completion.Text{Text: "hello"}}},
		{Role: completion.User, Content: []completion.Content{completion.Text{Text: "and?"}}},
	}}

	res, err := p.completions.Complete(context.Background(), nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Message.Content[0].(completion.Text).Text != "ok" {
		t.Fatalf("unexpected answer %+v", res)
	}

	if _, ok := opts.Messages[1].Content[0].(completion.Thinking); !ok {
		t.Fatal("the history of the caller must not be modified")
	}

	reqs := bodies()
	retry, _ := json.Marshal(reqs[1])
	if len(reqs) != 2 || strings.Contains(string(retry), "sig-old") || !strings.Contains(string(retry), "hello") {
		t.Fatalf("the retry must go without the thinking, but with the text, got %s", retry)
	}
}

// A stream is adjusted like a completion, because the refusal comes before the first event.
func TestStreamAdjustsToTheModel(t *testing.T) {
	p, bodies := newModelServer(t)
	opts := completion.Options{Model: "claude-opus-5-5", Messages: question(), Thinking: completion.ThinkingOff}
	for _, err := range p.completions.Stream(context.Background(), nil, opts) {
		if err != nil && !strings.Contains(err.Error(), "decode") {
			t.Fatal(err)
		}
	}

	if reqs := bodies(); len(reqs) != 2 || reqs[1]["thinking"] != nil {
		t.Fatalf("the stream must be repeated without turning thinking off, got %v", reqs)
	}
}
