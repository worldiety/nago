// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package completion

import (
	"fmt"
	"slices"
)

// WithProvider returns the messages with every file reference (see [Source.Provider]), every [ServerBlock] and every
// [Thinking] and [RedactedThinking], whose provider is unknown, marked as coming from the provider id. It marks what a provider has just produced, and the
// history of a conversation, which was held before the marks existed, with the provider it was held with. Marked
// content is kept as it is. An empty id or messages without unmarked content are returned unchanged; the input is
// never modified.
func WithProvider(messages []Message, id string) []Message {
	if id == "" {
		return messages
	}

	return MapContent(messages, func(c Content) (Content, bool) {
		switch v := c.(type) {
		case Media:
			if v.Source.FileID.IsSome() && v.Source.Provider == "" {
				v.Source.Provider = id
				return v, true
			}
		case ServerBlock:
			if v.Provider == "" {
				v.Provider = id
				return v, true
			}
		case Thinking:
			if v.Provider == "" {
				v.Provider = id
				return v, true
			}
		case RedactedThinking:
			if v.Provider == "" {
				v.Provider = id
				return v, true
			}
		}

		return c, false
	})
}

// ForProvider returns the history as the provider id may receive it. A file reference and a [ServerBlock] are only
// valid at the provider which made them, e.g. after a conversation moved from the Nago AI Service to a direct
// connection, its files and search results would make the request fail. Therefore a file reference of another
// provider becomes a text, which names the file, and a server block of another provider its
// [ServerBlock.Summary]; the citations of the texts of such a message are dropped, because they refer to the
// replaced blocks. A [Thinking] or [RedactedThinking] of another provider is dropped, because its signature is
// valid only there and the reasoning of a former answer is not needed anymore. Content of an unknown provider is
// kept, see [WithProvider]. The input is never modified.
func ForProvider(messages []Message, id string) []Message {
	if id == "" {
		return messages
	}

	foreign := func(p string) bool { return p != "" && p != id }

	return mapMessages(messages, func(m Message) (Message, bool) {
		dropped := false
		if slices.ContainsFunc(m.Content, func(c Content) bool { return foreignThinking(c, foreign) }) {
			m.Content = slices.DeleteFunc(slices.Clone(m.Content), func(c Content) bool { return foreignThinking(c, foreign) })
			dropped = true
		}

		replaced := false
		content, changed := mapContentList(m.Content, func(c Content) (Content, bool) {
			switch v := c.(type) {
			case Media:
				if v.Source.FileID.IsSome() && foreign(v.Source.Provider) {
					return Text{Text: foreignMediaText(v)}, true
				}
			case ServerBlock:
				if foreign(v.Provider) {
					replaced = true
					return Text{Text: v.Summary(flattenedRunes)}, true
				}
			}

			return c, false
		})

		if replaced {
			content, _ = mapContentList(content, func(c Content) (Content, bool) {
				if t, ok := c.(Text); ok && len(t.Citations) > 0 {
					t.Citations = nil
					return t, true
				}

				return c, false
			})
		}

		m.Content = content
		return m, changed || dropped
	})
}

// foreignThinking reports whether c is a [Thinking] or a [RedactedThinking] of another provider.
func foreignThinking(c Content, foreign func(string) bool) bool {
	switch v := c.(type) {
	case Thinking:
		return foreign(v.Provider)
	case RedactedThinking:
		return foreign(v.Provider)
	default:
		return false
	}
}

// foreignMediaText tells the model about a file, which another provider holds.
func foreignMediaText(m Media) string {
	if m.Name != "" {
		return fmt.Sprintf("[attachment %q (%s) was given to another AI provider and is not available here]", m.Name, m.MimeType)
	}

	return fmt.Sprintf("[an attachment of type %s was given to another AI provider and is not available here]", m.MimeType)
}

// MapContent returns the messages with fn applied to every block, also to the content of a [ToolResult]. fn returns
// the block to keep and whether it changed. Messages without a change are shared, the input is never modified, and
// without any change the messages are returned as they are.
func MapContent(messages []Message, fn func(Content) (Content, bool)) []Message {
	return mapMessages(messages, func(m Message) (Message, bool) {
		content, changed := mapContentList(m.Content, fn)
		m.Content = content
		return m, changed
	})
}

// mapMessages applies fn to every message and returns the result, if fn changed at least one message, else the
// messages as they are. Unchanged messages are shared, the input is never modified.
func mapMessages(messages []Message, fn func(Message) (Message, bool)) []Message {
	var out []Message
	for i, m := range messages {
		mapped, changed := fn(m)
		if !changed {
			if out != nil {
				out = append(out, m)
			}

			continue
		}

		if out == nil {
			out = make([]Message, 0, len(messages))
			out = append(out, messages[:i]...)
		}

		out = append(out, mapped)
	}

	if out == nil {
		return messages
	}

	return out
}

// mapContentList applies fn to every block, also to the content of a [ToolResult], and tells whether a block
// changed. The input is never modified; without a change it is returned as it is.
func mapContentList(in []Content, fn func(Content) (Content, bool)) ([]Content, bool) {
	var out []Content
	for i, c := range in {
		mapped, changed := fn(c)
		if tr, ok := mapped.(ToolResult); ok {
			if nested, nestedChanged := mapContentList(tr.Content, fn); nestedChanged {
				tr.Content = nested
				mapped, changed = tr, true
			}
		}

		if !changed {
			if out != nil {
				out = append(out, c)
			}

			continue
		}

		if out == nil {
			out = make([]Content, 0, len(in))
			out = append(out, in[:i]...)
		}

		out = append(out, mapped)
	}

	if out == nil {
		return in, false
	}

	return out, true
}
