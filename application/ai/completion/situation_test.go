// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package completion

import (
	"encoding/json"
	"strings"
	"testing"
)

func userTurn(content ...Content) Message {
	return Message{Role: User, Content: content}
}

func answer(s string) Message {
	return Message{Role: Assistant, Content: []Content{Text{Text: s}}}
}

// A situation goes before the first message, again only after it changed, and again after a compaction left it out.
func TestWithSituation(t *testing.T) {
	question := []Content{Text{Text: "was siehst du?"}}

	first := WithSituation(nil, question, "Route: /a")
	if len(first) != 2 || !first[0].(Text).Situation || !strings.Contains(first[0].(Text).Text, "Route: /a") || first[1].(Text).Text != "was siehst du?" {
		t.Fatalf("the first message must begin with the situation, got %+v", first)
	}

	history := []Message{userTurn(first...), answer("Seite A")}
	if same := WithSituation(history, question, "Route: /a"); len(same) != 1 {
		t.Fatalf("an unchanged situation must not be sent again, got %+v", same)
	}

	changed := WithSituation(history, question, "Route: /b")
	if len(changed) != 2 || !strings.Contains(changed[0].(Text).Text, "Route: /b") {
		t.Fatalf("a changed situation must be sent, got %+v", changed)
	}

	// the user went back: the last situation the model read is /b, thus /a is sent again
	history = append(history, userTurn(changed...), answer("Seite B"))
	if back := WithSituation(history, question, "Route: /a"); len(back) != 2 {
		t.Fatalf("the situation must be compared with the last one, got %+v", back)
	}

	// a compaction summarized the turns with the situation
	compacted := []Message{userTurn(Text{Text: summaryMarker + "frühere Züge"}), answer("ok")}
	if again := WithSituation(compacted, question, "Route: /b"); len(again) != 2 {
		t.Fatalf("a situation, which the model does not read any more, must be sent again, got %+v", again)
	}

	if none := WithSituation(history, question, "  "); len(none) != 1 {
		t.Fatalf("an empty situation must not be sent, got %+v", none)
	}

	if len(question) != 1 {
		t.Fatal("the input must not be modified")
	}
}

// The user does not see a situation, and it survives the session.
func TestSituationIsHiddenAndKept(t *testing.T) {
	text := SituationText("Route: /a")
	if text.Shown() != "" {
		t.Fatalf("the user must not see the situation, got %q", text.Shown())
	}

	buf, err := json.Marshal(userTurn(text))
	if err != nil {
		t.Fatal(err)
	}

	var msg Message
	if err := json.Unmarshal(buf, &msg); err != nil {
		t.Fatal(err)
	}
	if got := msg.Content[0].(Text); !got.Situation || got.Text != text.Text {
		t.Fatalf("the situation must be kept, got %+v", got)
	}

	flat := FlattenServerBlocks([]Message{userTurn(text), {Role: Assistant, Content: []Content{ServerBlock{Raw: json.RawMessage(`{"type":"server_tool_use","id":"s","name":"web_search","input":{}}`)}}}})
	if got := flat[0].Content[0].(Text); !got.Situation {
		t.Fatalf("flattening must keep the situation, got %+v", got)
	}
}
