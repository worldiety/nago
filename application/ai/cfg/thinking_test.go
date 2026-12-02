// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgai

import (
	"testing"

	"go.wdy.de/nago/application/ai/completion"
)

// Every choice of the picker has a label and its thinking; an empty or unknown choice leaves it to the provider,
// and the budgets fit into the default limit of an answer.
func TestThinkingChoices(t *testing.T) {
	want := map[ThinkingChoice]completion.ThinkingMode{
		"":                     completion.ThinkingAuto,
		"bogus":                completion.ThinkingAuto,
		ThinkingChoiceAuto:     completion.ThinkingAuto,
		ThinkingChoiceOff:      completion.ThinkingOff,
		ThinkingChoiceAdaptive: completion.ThinkingAdaptive,
		ThinkingChoiceLow:      completion.ThinkingBudgeted,
		ThinkingChoiceMedium:   completion.ThinkingBudgeted,
		ThinkingChoiceHigh:     completion.ThinkingBudgeted,
	}

	for c, mode := range want {
		if got, _ := c.Options(); got != mode {
			t.Errorf("%q: got %q, want %q", c, got, mode)
		}
	}

	labels := map[string]bool{}
	for _, c := range ThinkingChoices {
		if labels[c.Label()] {
			t.Errorf("the label of %q is not unique", c)
		}
		labels[c.Label()] = true

		if _, budget := c.Options(); budget >= DefaultAssistantMaxTokens {
			t.Errorf("the budget of %q leaves no room for the answer", c)
		}
	}
}
