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

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/file"
)

func provenanceHistory() []Message {
	return []Message{
		{Role: User, Content: []Content{
			Text{Text: "look at these"},
			Media{MimeType: file.PDF, Name: "offer.pdf", Source: Source{FileID: option.Some(file.ID("f-unknown"))}},
			Media{MimeType: file.PNG, Name: "logo.png", Source: Source{FileID: option.Some(file.ID("f-nais")), Provider: "nais"}},
			Media{MimeType: file.PNG, Source: Source{Data: []byte{1, 2, 3}}},
		}},
		{Role: Assistant, Content: []Content{
			ServerBlock{Raw: json.RawMessage(`{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{"query":"nago release"}}`), Provider: "nais"},
			Text{Text: "nago was released", Citations: json.RawMessage(`[{"type":"web_search_result_location"}]`)},
		}},
		{Role: User, Content: []Content{
			ToolResult{ToolCallID: "t1", Content: []Content{
				Media{MimeType: file.PDF, Name: "nested.pdf", Source: Source{FileID: option.Some(file.ID("f-nested"))}},
			}},
		}},
	}
}

// Content of an unknown provider gets the provider, which held the conversation; marked content and inline data
// stay as they are, and the input is not modified.
func TestWithProviderMarksOnlyUnknownContent(t *testing.T) {
	in := provenanceHistory()
	out := WithProvider(in, "anthropic")

	if got := out[0].Content[1].(Media).Source.Provider; got != "anthropic" {
		t.Fatalf("an unmarked file must be marked, got %q", got)
	}
	if got := out[0].Content[2].(Media).Source.Provider; got != "nais" {
		t.Fatalf("a marked file must keep its provider, got %q", got)
	}
	if got := out[0].Content[3].(Media).Source.Provider; got != "" {
		t.Fatalf("inline data refers to no provider, got %q", got)
	}
	if got := out[1].Content[0].(ServerBlock).Provider; got != "nais" {
		t.Fatalf("a marked server block must keep its provider, got %q", got)
	}
	if got := out[2].Content[0].(ToolResult).Content[0].(Media).Source.Provider; got != "anthropic" {
		t.Fatalf("a file within a tool result must be marked, got %q", got)
	}

	if in[0].Content[1].(Media).Source.Provider != "" || in[2].Content[0].(ToolResult).Content[0].(Media).Source.Provider != "" {
		t.Fatal("the input must not be modified")
	}

	if out := WithProvider(in, ""); &out[0] != &in[0] {
		t.Fatal("without a provider the history must be returned as it is")
	}
}

// A conversation which moves to another provider keeps its files and search results readable as text, instead of
// sending ids, which the new provider does not know.
func TestForProviderReplacesForeignContent(t *testing.T) {
	in := provenanceHistory()
	out := ForProvider(in, "anthropic")

	foreignFile, ok := out[0].Content[2].(Text)
	if !ok || !strings.Contains(foreignFile.Text, "logo.png") {
		t.Fatalf("a file of another provider must become a text naming it, got %#v", out[0].Content[2])
	}
	if _, ok := out[0].Content[1].(Media); !ok {
		t.Fatal("a file of an unknown provider must be kept")
	}
	if _, ok := out[0].Content[3].(Media); !ok {
		t.Fatal("inline data must be kept")
	}

	summary, ok := out[1].Content[0].(Text)
	if !ok || !strings.Contains(summary.Text, "nago release") {
		t.Fatalf("a server block of another provider must become its summary, got %#v", out[1].Content[0])
	}
	if cited := out[1].Content[1].(Text); len(cited.Citations) != 0 || cited.Text != "nago was released" {
		t.Fatalf("the citations of a replaced search must be dropped and the text kept, got %#v", cited)
	}

	if _, ok := in[0].Content[2].(Media); !ok || len(in[1].Content[1].(Text).Citations) == 0 {
		t.Fatal("the input must not be modified")
	}

	// at the provider which made them, everything is replayed
	if same := ForProvider(in, "nais"); &same[0] != &in[0] {
		t.Fatal("a history without foreign content must be returned as it is")
	}
}

// The marks survive the persistence of a session, and content stored before they existed still decodes.
func TestProvenanceIsPersisted(t *testing.T) {
	msg := Message{Role: Assistant, Content: []Content{
		ServerBlock{Raw: json.RawMessage(`{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{}}`), Provider: "nais"},
		Media{MimeType: file.PDF, Name: "offer.pdf", Source: Source{FileID: option.Some(file.ID("f1")), Provider: "anthropic"}},
	}}

	buf, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}

	var back Message
	if err := json.Unmarshal(buf, &back); err != nil {
		t.Fatal(err)
	}

	if back.Content[0].(ServerBlock).Provider != "nais" {
		t.Fatalf("the provider of a server block must be kept, got %s", buf)
	}
	if m := back.Content[1].(Media); m.Name != "offer.pdf" || m.Source.Provider != "anthropic" {
		t.Fatalf("name and provider of a file must be kept, got %+v", m)
	}

	var old Message
	if err := json.Unmarshal([]byte(`{"role":"assistant","content":[{"type":"server","raw":{"type":"server_tool_use","id":"x","name":"web_search","input":{}}},{"type":"media","media":{"mimeType":"application/pdf","source":{"fileId":"f1"}}}]}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Content[0].(ServerBlock).Provider != "" || old.Content[1].(Media).Source.Provider != "" {
		t.Fatal("content stored before the marks must decode without a provider")
	}
}

// The reasoning of another provider is dropped, because its signature is valid only there; the own and an unknown
// one are kept, and the marks survive the persistence.
func TestForProviderDropsForeignThinking(t *testing.T) {
	in := []Message{
		{Role: User, Content: []Content{Text{Text: "hi"}}},
		{Role: Assistant, Content: []Content{
			Thinking{Text: "anthropic", Signature: "sig-a", Provider: "anthropic"},
			RedactedThinking{Data: "enc-a", Provider: "anthropic"},
			Thinking{Text: "unknown", Signature: "sig-u"},
			Thinking{Text: "openai", Signature: "enc-o", Provider: "openai"},
			Text{Text: "hello"},
		}},
	}

	marked := WithProvider(in, "openai")
	if marked[1].Content[2].(Thinking).Provider != "openai" || marked[1].Content[0].(Thinking).Provider != "anthropic" {
		t.Fatalf("only an unmarked thinking must be marked, got %#v", marked[1].Content)
	}

	out := ForProvider(in, "openai")
	if len(out[1].Content) != 3 {
		t.Fatalf("the thinking of another provider must be dropped, got %#v", out[1].Content)
	}
	if out[1].Content[0].(Thinking).Text != "unknown" || out[1].Content[1].(Thinking).Text != "openai" {
		t.Fatalf("the own and an unknown thinking must be kept in order, got %#v", out[1].Content)
	}
	if len(in[1].Content) != 5 {
		t.Fatal("the input must not be modified")
	}
	if same := ForProvider(in[:1], "openai"); &same[0] != &in[0] {
		t.Fatal("a history without foreign content must be returned as it is")
	}

	buf, err := json.Marshal(in[1])
	if err != nil {
		t.Fatal(err)
	}
	var back Message
	if err := json.Unmarshal(buf, &back); err != nil {
		t.Fatal(err)
	}
	if back.Content[0].(Thinking).Provider != "anthropic" || back.Content[1].(RedactedThinking).Provider != "anthropic" {
		t.Fatalf("the provider of a thinking must be kept, got %s", buf)
	}
}
