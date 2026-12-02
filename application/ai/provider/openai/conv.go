// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
)

// minOutputTokens is the smallest max_output_tokens the API accepts.
const minOutputTokens = 16

// cheapOutputTokens is the limit, below which a request of [completion.ThinkingAuto] does not reason, because the
// reasoning of a model counts against the limit and would leave nothing for the answer, e.g. of a title.
const cheapOutputTokens = 1024

// buildRequest translates the stateless [completion.Options] into the request of the Responses API, considering
// what the model refused before, see [openaiProvider.adjustRequest]:
//   - the system prompt becomes the leading developer message, because the API caches only the input; the
//     instructions of the API count as part of the turn,
//   - the history becomes the input items, see toAPIInput,
//   - the [completion.WebSearch] becomes the web search tool, which also opens the pages it found; a
//     [completion.WebFetch] alone has no counterpart and is ignored,
//   - the thinking mode becomes the reasoning effort, and the encrypted reasoning is requested, so that it can be
//     replayed without storage,
//   - temperature and top_p go only to a model without reasoning, because the reasoning models refuse them,
//   - stop sequences and metadata have no counterpart and are ignored.
func (p *openaiProvider) buildRequest(opts completion.Options) (apiRequest, error) {
	// files, server blocks and reasoning of another provider are not valid here
	opts.Messages = completion.ForProvider(opts.Messages, string(p.id))

	req := apiRequest{
		Model: string(opts.Model),
		Store: false,
	}

	maxTokens := opts.MaxTokens
	if maxTokens <= 0 {
		maxTokens = p.cfg.MaxTokens
	}
	if maxTokens > 0 {
		req.MaxOutputTokens = max(maxTokens, minOutputTokens)
	}

	reasons := isReasoningModel(opts.Model) && !p.has(opts.Model, quirkNoReasoning)
	if !reasons && !p.has(opts.Model, quirkNoSampling) {
		if opts.Temperature.IsSome() {
			v := opts.Temperature.Unwrap()
			req.Temperature = &v
		}

		if opts.TopP.IsSome() {
			v := opts.TopP.Unwrap()
			req.TopP = &v
		}
	}

	if search, ok := p.webSearch(opts); ok {
		req.Tools = append(req.Tools, search)
		req.Include = append(req.Include, "web_search_call.action.sources")
		if n := maxServerToolCalls(opts.ServerTools); n > 0 {
			req.MaxToolCalls = n
		}
	}

	for _, t := range opts.Tools {
		req.Tools = append(req.Tools, toAPITool(t))
	}

	if len(req.Tools) > 0 {
		req.ToolChoice = toAPIToolChoice(opts.ToolChoice)
	}

	// the reasoning of a former answer is replayed only to the model, which made it, and only if it reasons
	var replay model.ID
	if r := p.reasoning(opts); r != nil {
		req.Reasoning = r
		req.Include = append(req.Include, "reasoning.encrypted_content")
		replay = opts.Model
	}

	input, err := toAPIInput(opts.Messages, replay)
	if err != nil {
		return apiRequest{}, err
	}

	if strings.TrimSpace(opts.System) != "" {
		input = append([]any{apiMessageItem{Type: "message", Role: "developer", Content: opts.System}}, input...)
	}
	req.Input = input

	return req, nil
}

// webSearch returns the web search tool, if the request has a [completion.WebSearch] and the model searches.
func (p *openaiProvider) webSearch(opts completion.Options) (apiWebSearchTool, bool) {
	i := slices.IndexFunc(opts.ServerTools, func(t completion.ServerTool) bool { return t.Kind == completion.WebSearch })
	if i < 0 || p.has(opts.Model, quirkNoWebSearch) {
		return apiWebSearchTool{}, false
	}

	t := opts.ServerTools[i]
	tool := apiWebSearchTool{Type: "web_search", UserLocation: apiUserLocation{Type: "approximate"}}
	if len(t.AllowedDomains) > 0 || len(t.BlockedDomains) > 0 {
		tool.Filters = &apiSearchFilters{AllowedDomains: t.AllowedDomains, BlockedDomains: t.BlockedDomains}
	}

	return tool, true
}

// maxServerToolCalls returns the sum of the limits of the server tools, which the API counts together, or zero, if
// one of them has none.
func maxServerToolCalls(tools []completion.ServerTool) int {
	n := 0
	for _, t := range tools {
		if t.Kind != completion.WebSearch && t.Kind != completion.WebFetch {
			continue
		}

		if t.MaxUses <= 0 {
			return 0
		}

		n += t.MaxUses
	}

	return n
}

// isReasoningModel reports whether a model probably reasons. Only the families, which are known to not reason, are
// excluded: GPT-4, GPT-3.5 and the chat models like chat-latest. The request of another model, which refuses the
// reasoning, is repeated without it anyway, see adjustRequest.
func isReasoningModel(id model.ID) bool {
	s := strings.ToLower(string(id))
	for _, prefix := range []string{"gpt-4", "gpt-3"} {
		if strings.HasPrefix(s, prefix) {
			return false
		}
	}

	return !strings.Contains(s, "chat")
}

// reasoning returns the reasoning options of the request, or nil for a model without reasoning.
func (p *openaiProvider) reasoning(opts completion.Options) *apiReasoning {
	if !isReasoningModel(opts.Model) || p.has(opts.Model, quirkNoReasoning) {
		return nil
	}

	r := &apiReasoning{}
	if !p.has(opts.Model, quirkNoSummary) {
		r.Summary = "auto"
	}

	switch opts.Thinking {
	case completion.ThinkingOff:
		r.Effort = p.lowestEffort(opts.Model)
	case completion.ThinkingBudgeted:
		switch {
		case opts.ThinkingBudget <= 4096:
			r.Effort = "low"
		case opts.ThinkingBudget <= 16384:
			r.Effort = "medium"
		default:
			r.Effort = "high"
		}
	case completion.ThinkingAuto:
		if opts.MaxTokens > 0 && opts.MaxTokens < cheapOutputTokens {
			r.Effort = p.lowestEffort(opts.Model)
		}
	}

	return r
}

// lowestEffort returns the lowest effort, which the model knows: none, else minimal, else low.
func (p *openaiProvider) lowestEffort(m model.ID) string {
	switch {
	case !p.has(m, quirkNoEffortNone):
		return "none"
	case !p.has(m, quirkNoEffortMinimal):
		return "minimal"
	default:
		return "low"
	}
}

func toAPITool(t completion.ToolDef) apiFunctionTool {
	params := t.Schema
	if len(params) == 0 || string(params) == "null" {
		params = json.RawMessage(`{"type":"object","properties":{}}`)
	}

	// The schemas of the tools are not written for the strict mode, which requires every property and forbids
	// additional ones, thus it is turned off.
	return apiFunctionTool{Type: "function", Name: t.Name, Description: t.Description, Parameters: params, Strict: false}
}

func toAPIToolChoice(tc completion.ToolChoice) any {
	switch {
	case tc.Name != "":
		return apiFunctionChoice{Type: "function", Name: tc.Name}
	case tc.Mode == "any":
		return "required"
	case tc.Mode == "none":
		return "none"
	default:
		return "auto"
	}
}

// toAPIInput translates the history into the input items. A user message becomes the outputs of its tool results,
// followed by a message with its other content. An assistant message becomes its items in their order: its texts
// as a message, its reasoning, its function calls, and the searches of the web search, see replayServerBlock. The
// reasoning is replayed only, if it was made by the model, which replays it; an empty model replays none.
//
// No item carries the id, which the API gave it. The API checks a reasoning with an id for the item, which followed it,
// and an item with an id for its reasoning, by their ids. A search is replayed as text and a reasoning of another
// model is left out, so the ids would make such a request fail; the encrypted content of a reasoning is complete
// without its id.
func toAPIInput(messages []completion.Message, replay model.ID) ([]any, error) {
	var items []any
	for _, m := range messages {
		switch m.Role {
		case completion.Assistant:
			items = append(items, toAPIAssistantItems(m, replay)...)
		default:
			user, err := toAPIUserItems(m)
			if err != nil {
				return nil, err
			}
			items = append(items, user...)
		}
	}

	return items, nil
}

func toAPIUserItems(m completion.Message) ([]any, error) {
	var items []any
	var parts []any
	for _, c := range m.Content {
		switch v := c.(type) {
		case completion.ToolResult:
			out, err := toolResultOutput(v)
			if err != nil {
				return nil, err
			}
			items = append(items, apiFunctionCallOutputItem{Type: "function_call_output", CallID: v.ToolCallID, Output: out})
		case completion.Text:
			if strings.TrimSpace(v.Text) != "" {
				parts = append(parts, apiInputText{Type: "input_text", Text: v.Text})
			}
		case completion.Media:
			part, err := toAPIMediaPart(v)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)
		}
	}

	if len(parts) > 0 {
		items = append(items, apiMessageItem{Type: "message", Role: "user", Content: parts})
	}

	return items, nil
}

// toolResultOutput returns the output of a function call: the text of the result, or, if the result carries
// images or files, its parts.
func toolResultOutput(r completion.ToolResult) (any, error) {
	var texts []string
	var parts []any
	media := false
	for _, c := range r.Content {
		switch v := c.(type) {
		case completion.Text:
			texts = append(texts, v.Text)
			parts = append(parts, apiInputText{Type: "input_text", Text: v.Text})
		case completion.Media:
			part, err := toAPIMediaPart(v)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)
			media = true
		}
	}

	if media {
		return parts, nil
	}

	text := strings.Join(texts, "\n")
	if r.IsError && !strings.HasPrefix(strings.ToLower(text), "error") {
		text = "Error: " + text
	}

	return text, nil
}

// toAPIMediaPart returns an image as input_image, a text file as its text and any other file as input_file.
func toAPIMediaPart(m completion.Media) (any, error) {
	src := m.Source
	if isImageMime(m.MimeType) {
		part := apiInputImage{Type: "input_image", Detail: "auto"}
		switch {
		case len(src.Data) > 0:
			part.ImageURL = dataURL(m.MimeType, src.Data)
		case src.URL.IsSome():
			part.ImageURL = string(src.URL.Unwrap())
		case src.FileID.IsSome():
			part.FileID = string(src.FileID.Unwrap())
		default:
			return nil, fmt.Errorf("media content has no source data, url or file id")
		}

		return part, nil
	}

	if len(src.Data) > 0 && file.IsText(m.MimeType) {
		name := m.Name
		if name == "" {
			name = "attachment" + m.MimeType.Ext()
		}

		return apiInputText{Type: "input_text", Text: fmt.Sprintf("[%s]\n%s", name, src.Data)}, nil
	}

	part := apiInputFile{Type: "input_file"}
	switch {
	case len(src.Data) > 0:
		part.FileData = dataURL(m.MimeType, src.Data)
		part.Filename = uploadName(m.Name, m.MimeType)
	case src.URL.IsSome():
		part.FileURL = string(src.URL.Unwrap())
	case src.FileID.IsSome():
		part.FileID = string(src.FileID.Unwrap())
	default:
		return nil, fmt.Errorf("media content has no source data, url or file id")
	}

	return part, nil
}

func dataURL(mime file.Type, data []byte) string {
	return "data:" + string(mime) + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func isImageMime(t file.Type) bool {
	switch t {
	case file.PNG, file.JPEG, file.GIF, file.WEBP:
		return true
	default:
		return false
	}
}

// toAPIAssistantItems returns the items of an assistant message in their order. Consecutive texts are one message,
// with the text the model wrote, i.e. including its inline citations, see [completion.Text.Display]. A thinking
// is replayed only to the model, which made it; a thinking without encrypted content, e.g. of an unknown provider,
// cannot be replayed and is dropped, as is a redacted thinking, which only Anthropic knows.
func toAPIAssistantItems(m completion.Message, replay model.ID) []any {
	var items []any
	var text strings.Builder
	flush := func() {
		if strings.TrimSpace(text.String()) != "" {
			items = append(items, apiMessageItem{Type: "message", Role: "assistant", Content: text.String()})
		}
		text.Reset()
	}

	for _, c := range m.Content {
		switch v := c.(type) {
		case completion.Text:
			text.WriteString(v.Text)
		case completion.ServerBlock:
			if s := replayServerBlock(v); s != "" {
				if text.Len() > 0 && !strings.HasSuffix(text.String(), "\n") {
					text.WriteString("\n")
				}
				text.WriteString(s)
				text.WriteString("\n")
			}
		case completion.Thinking:
			if r, ok := toAPIReasoningItem(v, replay); ok {
				flush()
				items = append(items, r)
			}
		case completion.ToolCall:
			flush()
			args := string(v.Arguments)
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			items = append(items, apiFunctionCallItem{Type: "function_call", CallID: v.ID, Name: v.Name, Arguments: args})
		}
	}

	flush()
	return items
}

// replayServerBlock returns what the model reads of a former web search: the summary of a result, i.e. the query
// or page and the sources it found. Without storage, the API cannot replay the calls themselves. A call is left out,
// because its result names it.
func replayServerBlock(b completion.ServerBlock) string {
	if _, ok := b.Call(); ok {
		return ""
	}

	return b.Summary(0)
}

// toAPIReasoningItem returns the reasoning item of a thinking, if it carries the encrypted content of the
// reasoning and was made by the model, see fromAPIReasoning.
func toAPIReasoningItem(t completion.Thinking, replay model.ID) (apiReasoningItem, bool) {
	var sig reasoningSignature
	if replay == "" || t.Signature == "" || json.Unmarshal([]byte(t.Signature), &sig) != nil || sig.EncryptedContent == "" || sig.Model != string(replay) {
		return apiReasoningItem{}, false
	}

	item := apiReasoningItem{Type: "reasoning", Summary: []apiSummaryText{}, EncryptedContent: sig.EncryptedContent}
	for _, s := range sig.Summary {
		item.Summary = append(item.Summary, apiSummaryText{Type: "summary_text", Text: s})
	}

	return item, true
}

// reasoningSignature is the signature of a [completion.Thinking] of OpenAI: what the reasoning item needs to be
// replayed, and the model, which made it, because only that one can read it. The text of the thinking is the
// summary for the user, the signature keeps its parts. The id is kept, though not replayed, see toAPIInput.
type reasoningSignature struct {
	Model            string   `json:"model"`
	ID               string   `json:"id,omitempty"`
	Summary          []string `json:"summary,omitempty"`
	EncryptedContent string   `json:"encrypted_content"`
}

// fromAPIReasoning translates a reasoning item of the model into a thinking: its summary as text, the item as
// signature.
func fromAPIReasoning(item apiOutputItem, m model.ID) (completion.Thinking, bool) {
	sig := reasoningSignature{Model: string(m), ID: item.ID, EncryptedContent: item.EncryptedContent}
	var texts []string
	for _, s := range item.Summary {
		if strings.TrimSpace(s.Text) != "" {
			texts = append(texts, s.Text)
			sig.Summary = append(sig.Summary, s.Text)
		}
	}

	if sig.EncryptedContent == "" && len(texts) == 0 {
		return completion.Thinking{}, false
	}

	t := completion.Thinking{Text: strings.Join(texts, "\n\n")}
	if sig.EncryptedContent != "" {
		buf, err := json.Marshal(sig)
		if err == nil {
			t.Signature = string(buf)
		}
	}

	return t, true
}

// fromAPIResponse translates a response into a [completion.Result].
func fromAPIResponse(resp apiResponse, requested model.ID) completion.Result {
	var content []completion.Content
	toolCalls := false
	refused := false
	for _, item := range resp.Output {
		switch item.Type {
		case "message":
			for _, part := range item.Content {
				switch part.Type {
				case "output_text":
					for _, t := range citedTexts(part.Text, part.Annotations) {
						content = append(content, t)
					}
				case "refusal":
					refused = true
					if part.Refusal != "" {
						content = append(content, completion.Text{Text: part.Refusal})
					}
				}
			}
		case "function_call":
			toolCalls = true
			content = append(content, fromAPIFunctionCall(item))
		case "reasoning":
			if t, ok := fromAPIReasoning(item, requested); ok {
				content = append(content, t)
			}
		case "web_search_call":
			content = append(content, fromAPISearchCall(item)...)
		}
	}

	m := model.ID(resp.Model)
	if m == "" {
		m = requested
	}

	return completion.Result{
		Message:    completion.Message{Role: completion.Assistant, Content: content},
		StopReason: stopReason(resp, toolCalls, refused),
		Usage:      fromAPIUsage(resp),
		Model:      m,
	}
}

func fromAPIFunctionCall(item apiOutputItem) completion.ToolCall {
	args := json.RawMessage(item.Arguments)
	if len(strings.TrimSpace(item.Arguments)) == 0 || !json.Valid(args) {
		// a call cut off by the output limit carries no valid arguments; the tool reports them as invalid
		if len(strings.TrimSpace(item.Arguments)) == 0 {
			args = json.RawMessage("{}")
		} else {
			args, _ = json.Marshal(item.Arguments)
		}
	}

	id := item.CallID
	if id == "" {
		id = item.ID
	}

	return completion.ToolCall{ID: id, Name: item.Name, Arguments: args}
}

func stopReason(resp apiResponse, toolCalls, refused bool) completion.StopReason {
	if resp.Status == "incomplete" && resp.IncompleteDetails != nil {
		switch resp.IncompleteDetails.Reason {
		case "max_output_tokens":
			return completion.StopMaxTokens
		case "content_filter":
			return completion.StopRefusal
		}
	}

	switch {
	case refused:
		return completion.StopRefusal
	case toolCalls:
		return completion.StopToolUse
	default:
		return completion.StopEndTurn
	}
}

// fromAPIUsage returns the usage. The input tokens of the API include the cached ones, which the usage counts apart.
// The web searches are the billed ones, which the API counts, or else every search of the web search; every page it
// opened or searched in counts as a web fetch, though these are not billed.
func fromAPIUsage(resp apiResponse) completion.Usage {
	var res completion.Usage
	if u := resp.Usage; u != nil {
		cached := u.InputTokensDetails.CachedTokens
		res = completion.Usage{
			InputTokens:     max(u.InputTokens-cached, 0),
			OutputTokens:    u.OutputTokens,
			CacheReadTokens: cached,
		}
	}

	for _, item := range resp.Output {
		if item.Type != "web_search_call" {
			continue
		}

		if searchKind(item.Action) == completion.WebFetch {
			res.WebFetches++
		} else {
			res.WebSearches++
		}
	}

	if resp.ToolUsage != nil && resp.ToolUsage.WebSearch != nil {
		res.WebSearches = resp.ToolUsage.WebSearch.NumRequests
	}

	return res
}
