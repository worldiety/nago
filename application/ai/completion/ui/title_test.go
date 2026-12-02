// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion

import (
	"strings"
	"testing"

	"go.wdy.de/nago/application/ai/completion"
)

func TestCleanTitle(t *testing.T) {
	tests := map[string]string{
		"Rechnung prüfen":                "Rechnung prüfen",
		"„Rechnung prüfen“.":             "Rechnung prüfen",
		"Titel: \"Rechnung prüfen\"":     "Rechnung prüfen",
		"## **Rechnung prüfen**\nweiter": "Rechnung prüfen",
		"\n\n  Urlaub planen  \n":        "Urlaub planen",
		"":                               "",
		strings.Repeat("Wort ", 30):      strings.TrimSpace(strings.Repeat("Wort ", 12)) + "…",
	}

	for in, want := range tests {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMeaningful(t *testing.T) {
	user := func(s string) completion.Message {
		return completion.Message{Role: completion.User, Content: []completion.Content{completion.Text{Text: s}}}
	}
	answer := completion.Message{Role: completion.Assistant, Content: []completion.Content{completion.Text{Text: "ok"}}}

	if meaningful([]completion.Message{user("Hallo"), answer}) {
		t.Fatal("a greeting has no topic")
	}

	if meaningful([]completion.Message{user("Bitte prüfe die Rechnung")}) {
		t.Fatal("a conversation without an answer is not summarized")
	}

	if !meaningful([]completion.Message{user("Bitte prüfe die Rechnung"), answer}) {
		t.Fatal("expected a topic")
	}
}

// The situation of the user, which the application gives the model, is neither a topic nor part of the transcript.
func TestTitleIgnoresTheSituation(t *testing.T) {
	situation := completion.SituationText("--- Where the user currently is ---\nRoute: /invoices\nPurpose of this screen: lists all invoices")
	messages := []completion.Message{
		{Role: completion.User, Content: []completion.Content{situation, completion.Text{Text: "Hallo"}}},
		{Role: completion.Assistant, Content: []completion.Content{completion.Text{Text: "Hallo, wie kann ich helfen?"}}},
	}

	if meaningful(messages) {
		t.Fatal("the situation must not count as words of the user")
	}

	if got := transcript(messages); strings.Contains(got, "app_context") || strings.Contains(got, "/invoices") {
		t.Fatalf("the transcript must leave the situation out, got %q", got)
	}
}
