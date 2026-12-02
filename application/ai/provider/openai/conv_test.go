// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
)

func testProvider() *openaiProvider {
	return newProvider("openai", Settings{}, NewClient("", "", 0, false))
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	buf, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(buf)
}

// The request is stateless and carries the system prompt as leading developer message, the tools without strict mode
// and the web search with its domains, but without the location in the United States.
func TestBuildRequest(t *testing.T) {
	p := testProvider()
	req, err := p.buildRequest(completion.Options{
		Model:       "gpt-5.1",
		System:      "be brief",
		Messages:    []completion.Message{{Role: completion.User, Content: []completion.Content{completion.Text{Text: "hi"}}}},
		Tools:       []completion.ToolDef{{Name: "lookup", Description: "looks up", Schema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`)}, {Name: "now"}},
		ServerTools: []completion.ServerTool{{Kind: completion.WebSearch, MaxUses: 5, AllowedDomains: []string{"example.com"}}, completion.WebFetchTool()},
		ToolChoice:  completion.ToolChoice{Mode: "any"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := marshal(t, req)
	for _, want := range []string{
		`"model":"gpt-5.1"`,
		`"store":false`,
		`"input":[{"type":"message","role":"developer","content":"be brief"},{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]`,
		`{"type":"web_search","filters":{"allowed_domains":["example.com"]},"user_location":{"type":"approximate"}}`,
		`{"type":"function","name":"lookup","description":"looks up","parameters":{"type":"object","properties":{"q":{"type":"string"}}},"strict":false}`,
		`{"type":"function","name":"now","parameters":{"type":"object","properties":{}},"strict":false}`,
		`"tool_choice":"required"`,
		`"max_tool_calls":15`,
		`"reasoning":{"summary":"auto"}`,
		`"include":["web_search_call.action.sources","reasoning.encrypted_content"]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}

	if strings.Contains(got, "max_output_tokens") || strings.Contains(got, "instructions") {
		t.Errorf("unset options must be left to the model, got %s", got)
	}
}

// A reasoning model gets neither temperature nor top_p, because it refuses them.
func TestBuildRequestWithoutSamplingForReasoning(t *testing.T) {
	p := testProvider()
	req, err := p.buildRequest(completion.Options{
		Model:       "gpt-6.2-sol",
		Messages:    []completion.Message{{Role: completion.User, Content: []completion.Content{completion.Text{Text: "hi"}}}},
		Temperature: option.Some(0.2),
		TopP:        option.Some(0.9),
	})
	if err != nil {
		t.Fatal(err)
	}

	if req.Temperature != nil || req.TopP != nil || req.Reasoning == nil {
		t.Fatalf("a reasoning model must reason without sampling options, got %s", marshal(t, req))
	}

	for _, id := range []string{"gpt-4o", "gpt-4.1-mini", "chat-latest", "gpt-chat-latest"} {
		if isReasoningModel(model.ID(id)) {
			t.Errorf("%s does not reason", id)
		}
	}
}

// A web fetch alone has no counterpart, and a model without reasoning gets no reasoning options.
func TestBuildRequestWithoutSearchAndReasoning(t *testing.T) {
	p := testProvider()
	req, err := p.buildRequest(completion.Options{
		Model:       "gpt-4.1",
		Messages:    []completion.Message{{Role: completion.User, Content: []completion.Content{completion.Text{Text: "hi"}}}},
		ServerTools: []completion.ServerTool{completion.WebFetchTool()},
		Temperature: option.Some(0.2),
		MaxTokens:   8,
	})
	if err != nil {
		t.Fatal(err)
	}

	got := marshal(t, req)
	for _, unwanted := range []string{`"tools"`, `"reasoning"`, `"include"`, `"tool_choice"`} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected %s in %s", unwanted, got)
		}
	}
	if !strings.Contains(got, `"temperature":0.2`) || !strings.Contains(got, `"max_output_tokens":16`) {
		t.Errorf("the temperature must be sent and the limit raised to the minimum, got %s", got)
	}
}

// The thinking modes become efforts, and a cheap request, like a title, does not reason.
func TestReasoningEffort(t *testing.T) {
	p := testProvider()
	effort := func(opts completion.Options) string {
		opts.Model = "gpt-5.1"
		if r := p.reasoning(opts); r != nil {
			return r.Effort
		}
		return "<nil>"
	}

	if got := effort(completion.Options{}); got != "" {
		t.Errorf("auto must leave the effort to the model, got %q", got)
	}
	if got := effort(completion.Options{MaxTokens: 64}); got != "none" {
		t.Errorf("a cheap request must not reason, got %q", got)
	}
	if got := effort(completion.Options{Thinking: completion.ThinkingOff}); got != "none" {
		t.Errorf("off must be the lowest effort, got %q", got)
	}
	if got := effort(completion.Options{Thinking: completion.ThinkingBudgeted, ThinkingBudget: 32000}); got != "high" {
		t.Errorf("a large budget must be a high effort, got %q", got)
	}

	p.remember("gpt-5.1", quirkNoEffortNone)
	if got := effort(completion.Options{Thinking: completion.ThinkingOff}); got != "minimal" {
		t.Errorf("a model without none must get minimal, got %q", got)
	}
}

// The history becomes the input items: tool results first, then the rest of the user turn; an assistant turn keeps
// the order of its reasoning, texts and calls; searches are replayed as their summary.
func TestToAPIInput(t *testing.T) {
	sig := `{"model":"gpt-5.1","id":"rs_1","summary":["thought"],"encrypted_content":"enc"}`
	otherModel := `{"model":"o3","id":"rs_0","encrypted_content":"enc-o3"}`
	search := fromAPISearchCall(apiOutputItem{Type: "web_search_call", ID: "ws_1", Status: "completed", Action: &apiSearchAction{
		Type: "search", Query: "nago", Sources: []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		}{{Type: "url", URL: "https://nago.dev"}},
	}})

	assistant := []completion.Content{
		completion.Thinking{Text: "thought", Signature: sig},
		completion.Thinking{Text: "of another model", Signature: otherModel},
		completion.Thinking{Text: "unsigned"},
		completion.RedactedThinking{Data: "anthropic"},
	}
	assistant = append(assistant, search...)
	assistant = append(assistant,
		completion.Text{Text: "Nago is a platform ([nago.dev](https://nago.dev))", Display: "Nago is a platform", Citations: json.RawMessage(`[{"type":"url_citation","url":"https://nago.dev"}]`)},
		completion.Text{Text: "."},
		completion.ToolCall{ID: "call_1", Name: "lookup", Arguments: json.RawMessage(`{"q":"x"}`)},
	)

	history := []completion.Message{
		{Role: completion.User, Content: []completion.Content{
			completion.Text{Text: "what is nago?"},
			completion.Media{MimeType: file.PNG, Source: completion.Source{FileID: option.Some(file.ID("file-img"))}},
			completion.Media{MimeType: file.PDF, Name: "offer.pdf", Source: completion.Source{Data: []byte("%PDF")}},
			completion.Media{MimeType: file.DOCX, Source: completion.Source{FileID: option.Some(file.ID("file-doc"))}},
			completion.Media{MimeType: file.CSV, Name: "data.csv", Source: completion.Source{Data: []byte("a,b")}},
		}},
		{Role: completion.Assistant, Content: assistant},
		{Role: completion.User, Content: []completion.Content{
			completion.Media{MimeType: file.PNG, Source: completion.Source{FileID: option.Some(file.ID("file-att"))}},
			completion.ToolResult{ToolCallID: "call_1", Content: []completion.Content{completion.Text{Text: "found"}}, IsError: true},
		}},
	}

	items, err := toAPIInput(history, "gpt-5.1")
	if err != nil {
		t.Fatal(err)
	}

	got := marshal(t, items)
	want := `[` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"what is nago?"},{"type":"input_image","file_id":"file-img","detail":"auto"},{"type":"input_file","file_data":"data:application/pdf;base64,JVBERg==","filename":"offer.pdf"},{"type":"input_file","file_id":"file-doc"},{"type":"input_text","text":"[data.csv]\na,b"}]},` +
		`{"type":"reasoning","summary":[{"type":"summary_text","text":"thought"}],"encrypted_content":"enc"},` +
		`{"type":"message","role":"assistant","content":"[web_search result]\n- https://nago.dev\nNago is a platform ([nago.dev](https://nago.dev))."},` +
		`{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{\"q\":\"x\"}"},` +
		`{"type":"function_call_output","call_id":"call_1","output":"Error: found"},` +
		`{"type":"message","role":"user","content":[{"type":"input_image","file_id":"file-att","detail":"auto"}]}` +
		`]`
	if got != want {
		t.Fatalf("unexpected input\n got: %s\nwant: %s", got, want)
	}

	// a model without reasoning gets none
	items, err = toAPIInput(history, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := marshal(t, items); strings.Contains(got, `"reasoning"`) {
		t.Fatalf("a model without reasoning must get no reasoning, got %s", got)
	}
}

// A tool result with an image gets its parts as output.
func TestToolResultWithMedia(t *testing.T) {
	out, err := toolResultOutput(completion.ToolResult{ToolCallID: "c", Content: []completion.Content{
		completion.Text{Text: "the chart"},
		completion.Media{MimeType: file.PNG, Source: completion.Source{Data: []byte("png")}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if got := marshal(t, out); got != `[{"type":"input_text","text":"the chart"},{"type":"input_image","image_url":"data:image/png;base64,cG5n","detail":"auto"}]` {
		t.Fatalf("unexpected output %s", got)
	}
}

// A response becomes the assistant turn: the reasoning with its summary, the search as call and result, the cited
// text split at its citations, and the function call.
func TestFromAPIResponse(t *testing.T) {
	text := "Nago is a platform ([nago.dev](https://nago.dev?utm_source=openai)). It is written in Go ([go.dev](https://go.dev)) ([golang.org](https://golang.org)).\n\nDone."
	start1 := strings.Index(text, "([nago.dev]")
	end1 := strings.Index(text, "). It") + 1
	start2 := strings.Index(text, "([go.dev]")
	end2 := strings.Index(text, " ([golang")
	start3 := end2 + 1
	end3 := strings.Index(text, ").\n") + 1

	var resp apiResponse
	raw := `{"id":"resp_1","status":"completed","model":"gpt-5.1-2025","output":[` +
		`{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"**Searching**"}],"encrypted_content":"enc"},` +
		`{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"nago","sources":[{"type":"url","url":"https://nago.dev"},{"type":"url","url":"https://go.dev"}]}},` +
		`{"type":"web_search_call","id":"ws_2","status":"completed","action":{"type":"open_page","url":"https://nago.dev"}},` +
		`{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":` + marshal(t, text) + `,"annotations":[` +
		`{"type":"url_citation","start_index":` + itoa(start1) + `,"end_index":` + itoa(end1) + `,"url":"https://nago.dev?utm_source=openai","title":"Nago"},` +
		`{"type":"url_citation","start_index":` + itoa(start2) + `,"end_index":` + itoa(end2) + `,"url":"https://go.dev","title":"Go"},` +
		`{"type":"url_citation","start_index":` + itoa(start3) + `,"end_index":` + itoa(end3) + `,"url":"https://golang.org","title":"Golang"}` +
		`]}]},` +
		`{"type":"function_call","id":"fc_1","call_id":"call_1","name":"lookup","arguments":"{\"q\":\"x\"}"}` +
		`],"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":40},"output_tokens":20}}`
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}

	res := fromAPIResponse(resp, "gpt-5.1")
	if res.StopReason != completion.StopToolUse || res.Model != "gpt-5.1-2025" {
		t.Fatalf("unexpected result %+v", res)
	}
	if res.Usage != (completion.Usage{InputTokens: 60, OutputTokens: 20, CacheReadTokens: 40, WebSearches: 1, WebFetches: 1}) {
		t.Fatalf("unexpected usage %+v", res.Usage)
	}

	// the billed searches, which the API counts, win
	resp.ToolUsage = &apiToolUsage{WebSearch: &struct {
		NumRequests int `json:"num_requests"`
	}{NumRequests: 3}}
	if u := fromAPIResponse(resp, "gpt-5.1").Usage; u.WebSearches != 3 || u.WebFetches != 1 {
		t.Fatalf("unexpected usage %+v", u)
	}

	c := res.Message.Content
	if len(c) != 9 {
		t.Fatalf("expected 9 blocks, got %d: %#v", len(c), c)
	}

	thinking := c[0].(completion.Thinking)
	if thinking.Text != "**Searching**" {
		t.Fatalf("the summary must be the text of the thinking, got %q", thinking.Text)
	}
	if r, ok := toAPIReasoningItem(thinking, "gpt-5.1"); !ok || r.ID != "" || r.EncryptedContent != "enc" || r.Summary[0].Text != "**Searching**" {
		t.Fatalf("the thinking must replay its reasoning item without its id, got %+v", r)
	}
	if !strings.Contains(thinking.Signature, `"id":"rs_1"`) {
		t.Fatalf("the signature must keep the id, got %s", thinking.Signature)
	}

	call, ok := c[1].(completion.ServerBlock).Call()
	if !ok || call.Kind != completion.WebSearch || call.Query != "nago" || call.ID != "ws_1" {
		t.Fatalf("unexpected search call %+v", call)
	}
	result, ok := c[2].(completion.ServerBlock).Result()
	if !ok || result.CallID != "ws_1" || len(result.Sources) != 2 || result.Sources[1].URL != "https://go.dev" {
		t.Fatalf("unexpected search result %+v", result)
	}
	if call, _ := c[3].(completion.ServerBlock).Call(); call.Kind != completion.WebFetch || call.URL != "https://nago.dev" {
		t.Fatalf("an opened page must be a fetch, got %+v", call)
	}
	if result, _ := c[4].(completion.ServerBlock).Result(); result.Kind != completion.WebFetch || result.Sources[0].URL != "https://nago.dev" {
		t.Fatalf("unexpected fetch result %+v", result)
	}

	first := c[5].(completion.Text)
	if first.Display != "Nago is a platform" || first.Text != text[:end1] || first.Sources()[0].URL != "https://nago.dev?utm_source=openai" || first.Sources()[0].Title != "Nago" {
		t.Fatalf("unexpected first part %+v", first)
	}
	second := c[6].(completion.Text)
	if second.Display != ". It is written in Go" || len(second.Sources()) != 2 {
		t.Fatalf("adjacent citations must be one part, got %+v", second)
	}
	if rest := c[7].(completion.Text); rest.Text != ".\n\nDone." || rest.Display != "" || len(rest.Citations) != 0 {
		t.Fatalf("unexpected rest %+v", rest)
	}

	var joined strings.Builder
	for _, b := range c[5:8] {
		joined.WriteString(b.(completion.Text).Text)
	}
	if joined.String() != text {
		t.Fatalf("the parts must keep the text of the model, got %q", joined.String())
	}

	if tc := c[8].(completion.ToolCall); tc.ID != "call_1" || string(tc.Arguments) != `{"q":"x"}` {
		t.Fatalf("unexpected call %+v", tc)
	}
}

// Citations, whose positions do not fit, leave the text as the model wrote it.
func TestCitedTextsWithInvalidSpans(t *testing.T) {
	texts := citedTexts("plain text", []apiAnnotation{{Type: "url_citation", StartIndex: 2, EndIndex: 5, URL: "https://example.com"}})
	if len(texts) != 1 || texts[0].Text != "plain text" || len(texts[0].Citations) != 0 {
		t.Fatalf("unexpected texts %+v", texts)
	}
}

// The positions of the citations count characters, not bytes.
func TestCitedTextsCountCharacters(t *testing.T) {
	text := "Größe 🚀 ([example.com](https://example.com))!"
	runes := []rune(text)
	start := strings.Index(string(runes), "(")
	startRunes := len([]rune(text[:start]))
	texts := citedTexts(text, []apiAnnotation{{Type: "url_citation", StartIndex: startRunes, EndIndex: len(runes) - 1, URL: "https://example.com"}})
	if len(texts) != 2 || texts[0].Display != "Größe 🚀" || texts[1].Text != "!" {
		t.Fatalf("unexpected texts %+v", texts)
	}
}

// A refusal and a truncated answer have their stop reasons.
func TestStopReasons(t *testing.T) {
	refused := fromAPIResponse(apiResponse{Status: "completed", Output: []apiOutputItem{{Type: "message", Content: []apiOutputPart{{Type: "refusal", Refusal: "no"}}}}}, "m")
	if refused.StopReason != completion.StopRefusal || refused.Message.Content[0].(completion.Text).Text != "no" {
		t.Fatalf("unexpected refusal %+v", refused)
	}

	truncated := fromAPIResponse(apiResponse{Status: "incomplete", IncompleteDetails: &struct {
		Reason string `json:"reason"`
	}{Reason: "max_output_tokens"}}, "m")
	if truncated.StopReason != completion.StopMaxTokens || truncated.Model != "m" {
		t.Fatalf("unexpected truncation %+v", truncated)
	}
}

// A failed search is a result with an error.
func TestFailedSearch(t *testing.T) {
	blocks := fromAPISearchCall(apiOutputItem{Type: "web_search_call", ID: "ws_1", Status: "failed", Action: &apiSearchAction{Type: "search", Query: "x"}})
	if res, ok := blocks[1].(completion.ServerBlock).Result(); !ok || res.ErrorCode != "unavailable" {
		t.Fatalf("unexpected result %+v", res)
	}
}

func itoa(i int) string {
	buf, _ := json.Marshal(i)
	return string(buf)
}
