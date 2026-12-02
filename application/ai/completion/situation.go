// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package completion

import "strings"

// situationOpen and situationClose enclose a [SituationText], so the model tells it apart from what the user wrote.
const (
	situationOpen  = "<app_context>\nThe application attached this to the message, the user did not write it. It holds until a newer app_context follows.\n\n"
	situationClose = "\n</app_context>"
)

// SituationText returns the situation of the user, e.g. the page the user is on, as the text which goes before a
// message of the user, see [Text.Situation] and [WithSituation].
func SituationText(situation string) Text {
	return Text{Text: situationOpen + strings.TrimSpace(situation) + situationClose, Situation: true}
}

// WithSituation returns the input of a user turn, preceded by the situation of the user as a [SituationText], unless the
// situation is empty or the same as the last one in history, which is what the model reads of the conversation. Thus
// the model gets a situation once, and again only when it changed, e.g. after the user went to another page, and keeps
// the situations of the earlier messages.
//
// Unlike a system prompt, which describes the situation, it leaves the conversation before the new turn as it is.
// That is what the cache of a provider needs, and the newest models bind their thinking to it: a system prompt, which
// changes with every page, makes the provider read the whole conversation anew and the model lose its thinking.
//
// A situation, which a compaction left out of history, is sent again. The input is not modified. [Continue] sends
// the situation of [RunOptions.Situation] with the answers to the pending calls in the same way.
func WithSituation(history []Message, input []Content, situation string) []Content {
	text, ok := newSituation(history, situation)
	if !ok {
		return input
	}

	return append([]Content{text}, input...)
}

// newSituation returns the situation as a [SituationText], unless it is empty or the same as the last one in history,
// see [WithSituation].
func newSituation(history []Message, situation string) (Text, bool) {
	if strings.TrimSpace(situation) == "" {
		return Text{}, false
	}

	text := SituationText(situation)
	if last, ok := lastSituation(history); ok && last.Text == text.Text {
		return Text{}, false
	}

	return text, true
}

// isSituation reports whether c is a [Text.Situation].
func isSituation(c Content) bool {
	t, ok := c.(Text)
	return ok && t.Situation
}

// lastSituation returns the last [Text.Situation] of the history.
func lastSituation(history []Message) (Text, bool) {
	for i := len(history) - 1; i >= 0; i-- {
		content := history[i].Content
		for j := len(content) - 1; j >= 0; j-- {
			if t, ok := content[j].(Text); ok && t.Situation {
				return t, true
			}
		}
	}

	return Text{}, false
}
