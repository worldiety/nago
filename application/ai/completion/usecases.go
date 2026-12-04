// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package completion is a PROPOSAL for a stateless message API for the nago ai abstraction.
//
// A completion is fully stateless: the provider stores nothing, the caller always submits the entire history
// and receives a single assistant turn back. This maps 1:1 to:
//
//   - Anthropic "Messages" API   -> POST /v1/messages
//   - OpenAI "Chat Completions"  -> POST /v1/chat/completions
//   - OpenAI "Responses" API     -> POST /v1/responses
//
// The design deliberately follows the Anthropic content-block model, because it is the most general:
// system prompt is a dedicated field, tool results are carried as content blocks inside a user turn.
// An OpenAI provider can trivially translate this (system block -> system message, tool_result block ->
// role:"tool" message, tool_use block -> assistant.tool_calls).
package completion

import (
	"context"
	"encoding/json"
	"iter"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/presentation/core"
)

// Role of a message within the stateless history. We intentionally reuse only the two transport roles.
// A "system" prompt is modelled as [Options.System] (Anthropic style) and tool results are modelled as
// [ToolResult] content blocks inside a User message, so no extra roles are required.
type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
)

// Options is the stateless request. It contains the complete conversation history on every call.
type Options struct {
	// Model to run the completion against. Required.
	Model model.ID

	// System is the system / developer instruction. Maps to Anthropic "system" and to an OpenAI
	// system/developer message. Optional.
	System string

	// Messages is the full, ordered history. Must not be empty and should usually end with a User message
	// (or a User message carrying [ToolResult] blocks when continuing after a tool call).
	Messages []Message

	// Tools advertises the function tools the model may call. Optional.
	Tools []ToolDef

	// ServerTools are the tools the provider runs itself, see [ServerTool]. Their names must differ from the
	// names of Tools. Optional.
	ServerTools []ServerTool

	// ToolChoice controls whether/which tool must be used. Optional (zero value = auto).
	ToolChoice ToolChoice

	// MaxTokens caps the generated output tokens. Anthropic requires this; OpenAI treats it as optional.
	MaxTokens int

	// Temperature in [0..1]. Optional.
	Temperature option.Opt[float64]

	// TopP nucleus sampling. Optional.
	TopP option.Opt[float64]

	// StopSequences are custom strings that stop generation. Optional.
	StopSequences []string

	// Metadata is opaque provider metadata (e.g. Anthropic metadata.user_id). Optional.
	Metadata map[string]string

	// Thinking controls extended reasoning. The zero value [ThinkingAuto] lets the provider pick its
	// recommended default (adaptive thinking for Anthropic, where supported).
	Thinking ThinkingMode

	// ThinkingBudget is the reasoning token budget used with [ThinkingBudgeted]. Ignored otherwise.
	ThinkingBudget int
}

// ThinkingMode selects how extended reasoning is requested from the model.
type ThinkingMode string

const (
	// ThinkingAuto uses the provider default. For Anthropic this is adaptive thinking, unless the request
	// uses options that are incompatible with thinking (custom temperature/top_p or a forced tool choice). A
	// request with a MaxTokens below 1024, like a title, does not reason at Anthropic and OpenAI, because the
	// reasoning counts against the limit and would leave nothing for the answer.
	ThinkingAuto ThinkingMode = ""
	// ThinkingAdaptive lets the model decide itself whether and how much to think.
	ThinkingAdaptive ThinkingMode = "adaptive"
	// ThinkingBudgeted enables thinking with a fixed [Options.ThinkingBudget]. A model, which knows no budget,
	// like the Claude models since Opus 4.7, reasons with the effort, which corresponds to the budget.
	ThinkingBudgeted ThinkingMode = "budget"
	// ThinkingOff disables extended reasoning. A model, which always reasons, like the newest Claude models,
	// reasons as little as it can.
	ThinkingOff ThinkingMode = "off"
)

// Message is one turn in the stateless history.
type Message struct {
	Role    Role      `json:"role"`
	Content []Content `json:"content"`
}

// Content is the union of all supported content blocks. Use the concrete types below.
type Content interface {
	isContent()
}

// Text is a plain text block (Anthropic "text", OpenAI "text"/string content).
type Text struct {
	Text string `json:"text"`
	// Citations attribute the text to the sources of a [ServerTool], in the format of the provider. They must be
	// sent back unchanged, like a [ServerBlock]. Optional.
	Citations json.RawMessage `json:"citations,omitzero"`
	// Display is the text for the user instead of Text, e.g. "📎 handbook.pdf" for a text, which an application gives the
	// model instead of an attachment (OnAttach of the chat), or the part of an answer without the inline citation of
	// OpenAI, whose link the chat shows from Citations. The bubble of the chat, the preview of the session and the
	// transcript for its title show it, and the title counts such a text of the user as an attachment; the providers
	// read only Text. It is kept with the session. Optional: without it, the user sees Text.
	Display string `json:"display,omitzero"`
	// Situation marks the situation of the user, e.g. the page the user is on, which the application gives the model
	// before a message of the user, see [SituationText]. The user has not written it and does not see it: [Text.Shown]
	// is empty, thus the bubble of the chat, the preview of the session and the transcript for its title leave it out;
	// the providers read Text. It is kept with the session. Optional.
	Situation bool `json:"situation,omitzero"`
	// Attachment marks a text, which stands in for a file the user attached, e.g. a CSV or an SVG, which the model
	// reads as text. The chat shows the file instead of the text: an image like an SVG as a picture, any other file
	// as a chip, and offers its preview and download. The providers read Text. It is kept with the session. Optional.
	Attachment TextAttachment `json:"attachment,omitzero"`
}

func (Text) isContent() {}

// TextAttachment describes the file, for which a [Text] stands in, see [Text.Attachment]. The zero value is no file.
type TextAttachment struct {
	// Name is the file name, e.g. "logo.svg".
	Name string `json:"name,omitzero"`
	// MimeType classifies the file, e.g. "image/svg+xml". Optional.
	MimeType file.Type `json:"mimeType,omitzero"`
	// Start and End are the byte offsets of the file within [Text.Text], which surrounds it with a header and, if
	// the file is cut, a notice.
	Start int `json:"start,omitzero"`
	End   int `json:"end,omitzero"`
	// Truncated tells that the text holds only the beginning of the file, which therefore cannot be shown as a
	// picture.
	Truncated bool `json:"truncated,omitzero"`
}

// IsZero tells, whether the text stands in for no file.
func (a TextAttachment) IsZero() bool {
	return a.Name == ""
}

// Content returns the file within the text, see [TextAttachment.Start], or false, if the text stands in for no file
// or the offsets do not fit the text.
func (a TextAttachment) Content(text string) (string, bool) {
	if a.IsZero() || a.Start < 0 || a.End < a.Start || a.End > len(text) {
		return "", false
	}

	return text[a.Start:a.End], true
}

// Shown returns the text, which the user sees: nothing for a [Text.Situation], else Display if set, else Text.
func (t Text) Shown() string {
	if t.Situation {
		return ""
	}

	if t.Display != "" {
		return t.Display
	}

	return t.Text
}

// Source describes how binary content (image/document) is provided. Exactly one of the fields is set.
// This mirrors Anthropic's source.{base64|url|file} and OpenAI's image_url/file/file_id.
type Source struct {
	// Data is inline binary content; the provider base64-encodes it.
	Data []byte `json:"data,omitzero"`
	// URL references externally hosted content.
	URL option.Opt[core.URI] `json:"url,omitzero"`
	// FileID references a file previously uploaded via provider.Files() (Anthropic Files API / OpenAI files).
	FileID option.Opt[file.ID] `json:"fileId,omitzero"`
	// Provider is the identity of the provider, whose files hold FileID. A file id is valid only there: another
	// provider gets a text instead, see [ForProvider]. Empty means unknown, which counts as the provider of the
	// request, as it did before the field existed. Optional.
	Provider string `json:"provider,omitzero"`
}

// Media is an image or document content block. We keep the existing [file.Type] mime enumeration.
type Media struct {
	MimeType file.Type `json:"mimeType"`
	Source   Source    `json:"source"`
	// Name is the file name, e.g. "offer.pdf", which a provider passes on where its API takes one and which a
	// text names, which stands in for the media. Optional.
	Name string `json:"name,omitzero"`
}

func (Media) isContent() {}

// ToolCall is emitted by the assistant when it wants to call a tool (Anthropic "tool_use",
// OpenAI assistant.tool_calls[]).
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (ToolCall) isContent() {}

// ToolResult carries the result of a tool execution back to the model. In a request it lives inside a
// User message (Anthropic "tool_result"); an OpenAI provider maps it to a role:"tool" message.
type ToolResult struct {
	ToolCallID string    `json:"toolCallId"`
	Content    []Content `json:"content"`
	IsError    bool      `json:"isError,omitzero"`
}

func (ToolResult) isContent() {}

// Thinking is an extended-reasoning block (Anthropic "thinking"). Usually only present in responses.
type Thinking struct {
	Text      string `json:"text"`
	Signature string `json:"signature,omitzero"`
	// Provider is the identity of the provider, which produced the block. The signature is valid only there, thus
	// another provider does not get the block, see [ForProvider]. Empty means unknown, which counts as the provider
	// of the request, as it did before the field existed.
	Provider string `json:"provider,omitzero"`
}

func (Thinking) isContent() {}

// RedactedThinking is an encrypted reasoning block (Anthropic "redacted_thinking"). It carries no readable
// text but must be sent back unchanged within a tool loop, otherwise the provider rejects the request.
type RedactedThinking struct {
	Data string `json:"data"`
	// Provider is the identity of the provider, which produced the block, see [Thinking.Provider].
	Provider string `json:"provider,omitzero"`
}

func (RedactedThinking) isContent() {}

// ToolDef advertises a callable function tool. Schema is a JSON-Schema object describing the input.
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitzero"`
	Schema      json.RawMessage `json:"schema"`
}

// ToolChoice controls tool usage. Zero value means "auto".
type ToolChoice struct {
	// Mode auto|any|none. Empty == auto.
	Mode string `json:"mode,omitzero"`
	// Name forces a specific tool when set (Anthropic tool_choice.name / OpenAI named tool_choice).
	Name string `json:"name,omitzero"`
}

// StopReason explains why generation stopped.
type StopReason string

const (
	StopEndTurn      StopReason = "end_turn"
	StopMaxTokens    StopReason = "max_tokens"
	StopStopSequence StopReason = "stop_sequence"
	StopToolUse      StopReason = "tool_use"
	StopRefusal      StopReason = "refusal"
	// StopPauseTurn signals that the provider paused a long-running turn. The assistant message must be
	// sent back as-is so the model can resume; [Run] does this automatically.
	StopPauseTurn StopReason = "pause_turn"
)

// Usage reports token accounting. Cache fields are optional and may be zero for providers without prompt
// caching.
type Usage struct {
	InputTokens      int `json:"inputTokens"`
	OutputTokens     int `json:"outputTokens"`
	CacheReadTokens  int `json:"cacheReadTokens,omitzero"`
	CacheWriteTokens int `json:"cacheWriteTokens,omitzero"`
	// WebSearches and WebFetches count the calls of the [ServerTool]s, which a provider may bill apart from the
	// tokens.
	WebSearches int `json:"webSearches,omitzero"`
	WebFetches  int `json:"webFetches,omitzero"`
}

// Add returns the sum of both usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{
		InputTokens:      u.InputTokens + o.InputTokens,
		OutputTokens:     u.OutputTokens + o.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + o.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + o.CacheWriteTokens,
		WebSearches:      u.WebSearches + o.WebSearches,
		WebFetches:       u.WebFetches + o.WebFetches,
	}
}

// IsZero reports whether no tokens were accounted at all.
func (u Usage) IsZero() bool {
	return u == Usage{}
}

// Result is the single assistant turn returned by a completion.
type Result struct {
	// Message is the generated assistant message. Its Content may contain Text, Thinking and/or ToolCall
	// blocks. When StopReason == StopToolUse, feed the ToolCall results back as a follow-up User message
	// containing ToolResult blocks.
	Message Message `json:"message"`

	StopReason StopReason `json:"stopReason"`
	Usage      Usage      `json:"usage"`
	Model      model.ID   `json:"model"`
}

// Delta is a single streaming chunk. Either TextDelta or a (partial) ToolCall is set; the final chunk
// carries Done == true together with StopReason and Usage.
type Delta struct {
	TextDelta  string               `json:"textDelta,omitzero"`
	ToolCall   option.Opt[ToolCall] `json:"toolCall,omitzero"`
	Done       bool                 `json:"done,omitzero"`
	StopReason StopReason           `json:"stopReason,omitzero"`
	Usage      option.Opt[Usage]    `json:"usage,omitzero"`
}

// Completions is the stateless capability surface a Provider may expose.
//
// Complete and Stream take a [context.Context] as their first argument. Implementations must bind every
// outgoing request to it (e.g. via http.NewRequestWithContext), so that cancelling the context - a user
// pressing stop, a timeout of a sub task, a closed window - aborts an in-flight call instead of letting it run
// (and bill) to its end. A cancelled call returns an error satisfying errors.Is(err, ctx.Err()).
type Completions interface {
	// Models lists the models usable for stateless completions.
	Models(subject auth.Subject) iter.Seq2[model.Model, error]

	// Complete runs a single, blocking, stateless turn over the supplied history.
	// Defined errors:
	//   - [TooManyRequests] (identical to provider.TooManyRequests) if the rate limiter kicked in.
	//   - [ContextWindowExceeded] if the request does not fit into the context window.
	//   - the context error, if ctx was cancelled or its deadline passed.
	Complete(ctx context.Context, subject auth.Subject, opts Options) (Result, error)

	// Stream runs the same request but yields incremental [Delta] chunks. Providers that cannot stream may
	// return option.None for [Streaming].
	Stream(ctx context.Context, subject auth.Subject, opts Options) iter.Seq2[Delta, error]
}
