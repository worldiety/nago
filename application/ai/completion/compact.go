// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package completion

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/xstrings"
)

// Compaction defaults. They are deliberately conservative so the default behaviour is safe; tune them via
// [SummaryCompactorConfig] for specific workloads.
const (
	// DefaultKeepLastN is the number of most recent messages kept verbatim by [NewSummaryCompactor]. Older
	// messages are folded into a single summary message.
	DefaultKeepLastN = 6

	// DefaultMaxSummaryTokens caps the output tokens of the summarization completion, bounding the size of
	// the produced summary.
	DefaultMaxSummaryTokens = 2048

	// defaultSummaryPrompt instructs the model to produce a dense, information-preserving summary.
	defaultSummaryPrompt = "You are compacting a conversation to fit a limited context window. " +
		"Summarize the following transcript as densely as possible while preserving all facts, decisions, " +
		"open questions, user preferences, tool results and any information required to continue the task. " +
		"Prefer bullet points over prose. Do not add commentary, only the summary."

	// minChunkRunes is the smallest text size the summarizer attempts before it falls back to a plain
	// rune-safe truncation. It also bounds the recursion of the divide-and-conquer summarizer.
	minChunkRunes = 2000

	// maxSummaryDepth bounds the divide-and-conquer recursion when even a single chunk overflows the window.
	maxSummaryDepth = 8

	// summaryMarker opens the synthetic message of a summary.
	summaryMarker = "[Summary of earlier conversation]\n"
)

// SummaryCompactorConfig configures [NewSummaryCompactor].
type SummaryCompactorConfig struct {
	// KeepLastN is the number of most recent messages to keep verbatim. Zero means [DefaultKeepLastN].
	KeepLastN int

	// MaxSummaryTokens caps the generated summary length. Zero means [DefaultMaxSummaryTokens].
	MaxSummaryTokens int

	// Prompt overrides the summarization system prompt. Empty means a sensible default.
	Prompt string
}

// NewSummaryCompactor returns a [Compactor] that shrinks the history by summarizing the older messages into a
// single synthetic message while keeping the most recent ones verbatim. The summary is produced by issuing a
// completion request against the same model as the in-flight request (opts.Model).
//
// The strategy is robust and always terminates, regardless of the (unknown) context window size:
//
//   - It keeps the last N messages verbatim and folds everything before into one summary message. The split
//     point is moved so it never separates an assistant tool_use from its matching tool_result, keeping the
//     retained tail self-consistent.
//   - The older messages are rendered into a plain-text transcript and summarized via the model. If that
//     summarization request itself overflows the context window, the transcript is recursively split in half
//     (on rune boundaries) and summarized piece-wise (divide and conquer).
//   - As a final, guaranteed-to-succeed fallback, an oversized leaf chunk is truncated rune-safely via
//     [xstrings.EllipsisEnd] without calling the model at all.
//   - When there is nothing older than the kept messages but a former summary, or a summary would not make the
//     history smaller, the kept messages themselves are too large and the largest one is truncated instead.
//
// Because the produced summary is bounded by MaxSummaryTokens (or the truncation budget), the result is
// strictly smaller than the input whenever there is anything to compact, which guarantees progress for the
// retry loop in [Run].
func NewSummaryCompactor(cfg SummaryCompactorConfig) Compactor {
	keepLastN := cfg.KeepLastN
	if keepLastN <= 0 {
		keepLastN = DefaultKeepLastN
	}

	maxSummaryTokens := cfg.MaxSummaryTokens
	if maxSummaryTokens <= 0 {
		maxSummaryTokens = DefaultMaxSummaryTokens
	}

	prompt := cfg.Prompt
	if prompt == "" {
		prompt = defaultSummaryPrompt
	}

	return func(ctx context.Context, subject auth.Subject, c Completions, opts Options, history []Message) ([]Message, error) {
		if len(history) == 0 {
			return history, nil
		}

		start := splitIndex(history, keepLastN)
		prefix := history[:start]
		tail := history[start:]

		if len(prefix) == 0 || isSummaryOnly(prefix) {
			// Nothing older to summarize: fall back to rune-truncating the single largest message so the
			// request still shrinks and the run can make progress.
			return truncateLargest(history), nil
		}

		transcript := renderTranscript(prefix)
		summary, err := summarizeText(ctx, subject, c, opts, prompt, maxSummaryTokens, transcript, 0)
		if err != nil {
			return history, err
		}

		summaryMsg := Message{
			Role:    User,
			Content: []Content{Text{Text: summaryMarker + summary}},
		}

		out := make([]Message, 0, len(tail)+1)
		out = append(out, summaryMsg)
		out = append(out, tail...)
		if runeLen(out) >= runeLen(history) {
			return truncateLargest(history), nil
		}

		return out, nil
	}
}

// isSummaryOnly reports whether msgs is just the message of a former summary.
func isSummaryOnly(msgs []Message) bool {
	return len(msgs) == 1 && strings.HasPrefix(extractText(msgs[0]), summaryMarker)
}

// splitIndex computes the index of the first message to keep verbatim. It keeps up to keepLastN trailing
// messages and summarizes everything older. When the whole history already fits within the keep window the
// returned index is 0 (empty prefix), signalling the caller to fall back to truncation instead of
// summarizing the most recent messages. It never starts the retained tail on a message carrying tool_result
// blocks, which would dangle without their originating tool_use in the summarized prefix.
func splitIndex(history []Message, keepLastN int) int {
	n := len(history)

	start := n - keepLastN
	if start < 0 {
		start = 0
	}

	// Move the boundary forward while the first kept message would be a dangling tool_result or would open with
	// the deferred result of a server call in the summarized prefix.
	for start < n && (hasToolResult(history[start]) || opensWithServerResult(history[start])) {
		start++
	}

	return start
}

// summarizeText asks the model to summarize transcript. If the request overflows the context window it
// recursively splits the transcript in half (on rune boundaries) and summarizes both halves, joining the
// partial summaries. As a guaranteed fallback it rune-truncates the text without calling the model. However,
// a cancelled context is returned as error, because an excerpt would replace the history for good although
// nobody asked for a compaction anymore.
func summarizeText(ctx context.Context, subject auth.Subject, c Completions, opts Options, prompt string, maxSummaryTokens int, transcript string, depth int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	res, err := c.Complete(ctx, subject, Options{
		Model:     opts.Model,
		System:    prompt,
		MaxTokens: maxSummaryTokens,
		Messages: []Message{
			{Role: User, Content: []Content{Text{Text: transcript}}},
		},
	})
	if err == nil {
		if s := strings.TrimSpace(extractText(res.Message)); s != "" {
			return s, nil
		}
		// The model returned nothing usable; degrade to a rune-safe excerpt.
		return xstrings.EllipsisEnd(transcript, minChunkRunes), nil
	}

	// whatever the provider made of it, a cancelled context is the cause
	if cerr := ctx.Err(); cerr != nil {
		return "", cerr
	}

	if !errors.Is(err, ContextWindowExceeded) {
		// A non-overflow error (rate limit, transport, ...) cannot be fixed by splitting; degrade gracefully
		// to a rune-safe excerpt so the overall compaction still makes progress.
		return xstrings.EllipsisEnd(transcript, minChunkRunes), nil
	}

	// The transcript itself does not fit. Stop recursing once it is small enough or too deep and fall back to
	// a plain rune-safe truncation that cannot fail.
	if depth >= maxSummaryDepth || utf8.RuneCountInString(transcript) <= minChunkRunes {
		return xstrings.EllipsisEnd(transcript, minChunkRunes), nil
	}

	left, right := splitRunes(transcript)
	ls, err := summarizeText(ctx, subject, c, opts, prompt, maxSummaryTokens, left, depth+1)
	if err != nil {
		return "", err
	}

	rs, err := summarizeText(ctx, subject, c, opts, prompt, maxSummaryTokens, right, depth+1)
	if err != nil {
		return "", err
	}

	return ls + "\n" + rs, nil
}

// splitRunes splits s into two halves on a rune boundary, never cutting a multi-byte codepoint.
func splitRunes(s string) (string, string) {
	runes := []rune(s)
	mid := len(runes) / 2
	return string(runes[:mid]), string(runes[mid:])
}

// renderTranscript turns a slice of messages into a plain-text transcript. Rendering to text (instead of
// forwarding the structured messages) sidesteps any tool_use/tool_result pairing constraints of the
// providers when the prefix is summarized.
func renderTranscript(msgs []Message) string {
	var sb strings.Builder
	for _, m := range msgs {
		sb.WriteString(string(m.Role))
		sb.WriteString(":\n")
		for _, content := range m.Content {
			switch c := content.(type) {
			case Text:
				sb.WriteString(c.Text)
			case Thinking:
				sb.WriteString("[thinking] ")
				sb.WriteString(c.Text)
			case ToolCall:
				sb.WriteString(fmt.Sprintf("[tool call %s %s]", c.Name, string(c.Arguments)))
			case ToolResult:
				sb.WriteString("[tool result")
				if c.IsError {
					sb.WriteString(" error")
				}
				sb.WriteString("] ")
				sb.WriteString(extractText(Message{Content: c.Content}))
			case Media:
				sb.WriteString(fmt.Sprintf("[media %s]", c.MimeType))
			case ServerBlock:
				sb.WriteString(c.Summary(flattenedRunes))
			}
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

// extractText concatenates all Text blocks of a message, ignoring non-text content.
func extractText(m Message) string {
	var sb strings.Builder
	for _, content := range m.Content {
		if t, ok := content.(Text); ok {
			sb.WriteString(t.Text)
		}
	}
	return sb.String()
}

// WithoutThinking returns the messages without their thinking and redacted thinking; the texts and tool calls of the
// turns stay. The input is not modified.
func WithoutThinking(messages []Message) []Message {
	return withoutThinkingFrom(messages, 0)
}

// withoutThinkingFrom returns the messages, where every one from index from on goes without its thinking and redacted
// thinking. The input is not modified.
func withoutThinkingFrom(messages []Message, from int) []Message {
	out := slices.Clone(messages)
	for i := max(from, 0); i < len(out); i++ {
		if slices.ContainsFunc(out[i].Content, isThinking) {
			out[i] = Message{Role: out[i].Role, Content: slices.DeleteFunc(slices.Clone(out[i].Content), isThinking)}
		}
	}

	return out
}

func isThinking(c Content) bool {
	switch c.(type) {
	case Thinking, RedactedThinking:
		return true
	default:
		return false
	}
}

// firstChange returns the index of the first message of compacted, which is not the message of history at the same
// position, or the length of the shorter one, if one begins with the other.
func firstChange(history, compacted []Message) int {
	n := min(len(history), len(compacted))
	for i := range n {
		if !reflect.DeepEqual(history[i], compacted[i]) {
			return i
		}
	}

	return n
}

// opensWithServerResult reports whether the message carries the result of a server call, which is not in the
// message itself, i.e. a deferred one, see [ServerBlock].
func opensWithServerResult(m Message) bool {
	calls := map[string]bool{}
	for _, content := range m.Content {
		b, ok := content.(ServerBlock)
		if !ok {
			continue
		}
		if call, ok := b.Call(); ok {
			calls[call.ID] = true
		} else if res, ok := b.Result(); ok && !calls[res.CallID] {
			return true
		}
	}
	return false
}

// hasToolResult reports whether the message carries any tool_result content block.
func hasToolResult(m Message) bool {
	for _, content := range m.Content {
		if _, ok := content.(ToolResult); ok {
			return true
		}
	}
	return false
}

// truncateLargest returns a copy of history where the texts and tool results of the longest message are
// rune-truncated to half their size, but not below [minChunkRunes]. It is the last-resort path when there is no
// older prefix to summarize but the request still does not fit. A message which holds nothing longer than that is
// left alone, because it is not what makes a request overflow; [Run] reports it, if nothing shrank.
func truncateLargest(history []Message) []Message {
	out := make([]Message, len(history))
	copy(out, history)

	// The blocks of server tools must not be cut, but a fetched page is usually the largest part. Flattening all
	// of them keeps every call with its result, wherever it is.
	if HasServerBlocks(out) {
		return FlattenServerBlocks(out)
	}

	idx, maxLen := -1, 0
	for i, m := range out {
		if n := cuttableRunes(m.Content); n > maxLen {
			idx, maxLen = i, n
		}
	}
	if idx < 0 || maxLen == 0 {
		return out
	}

	out[idx] = Message{Role: out[idx].Role, Content: halveTexts(out[idx].Content)}
	return out
}

// cuttableRunes returns the rune count of what [halveTexts] may shorten.
func cuttableRunes(content []Content) int {
	total := 0
	for _, c := range content {
		switch c := c.(type) {
		case Text:
			total += utf8.RuneCountInString(c.Text)
		case ToolResult:
			total += cuttableRunes(c.Content)
		}
	}
	return total
}

// halveTexts returns a copy of content with its texts and the texts of its tool results cut to half their size, but
// not below [minChunkRunes]. A tool call and its result stay a pair.
func halveTexts(content []Content) []Content {
	out := make([]Content, len(content))
	copy(out, content)
	for i, c := range out {
		switch c := c.(type) {
		case Text:
			out[i] = Text{Text: xstrings.EllipsisEnd(c.Text, max(utf8.RuneCountInString(c.Text)/2, minChunkRunes))}
		case ToolResult:
			c.Content = halveTexts(c.Content)
			out[i] = c
		}
	}
	return out
}

// runeLen returns the total rune count across all messages, the metric [Run] uses to verify that a
// compaction strictly shrank the history.
func runeLen(history []Message) int {
	total := 0
	for _, m := range history {
		total += runeLenMsg(m)
	}
	return total
}

// runeLenMsg returns the rune count of the textual content of a single message.
func runeLenMsg(m Message) int {
	total := 0
	for _, content := range m.Content {
		switch c := content.(type) {
		case Text:
			total += utf8.RuneCountInString(c.Text)
		case Thinking:
			total += utf8.RuneCountInString(c.Text)
		case ToolCall:
			total += utf8.RuneCountInString(c.Name) + len(c.Arguments)
		case ToolResult:
			total += runeLenMsg(Message{Content: c.Content})
		case ServerBlock:
			total += len(c.Raw)
		}
	}
	return total
}
