// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package anthropic

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
)

// A WEBP image is sent as an image, and a file of another provider, e.g. of the Nago AI Service before the move to
// a direct connection, as a text instead of an id Anthropic does not know.
func TestBuildRequestMediaAndForeignFiles(t *testing.T) {
	p := &anthropicProvider{id: "direct", cfg: Settings{}}
	opts := completion.Options{
		Model: "claude-test",
		Messages: []completion.Message{{Role: completion.User, Content: []completion.Content{
			completion.Media{MimeType: file.WEBP, Source: completion.Source{Data: []byte("RIFF")}},
			completion.Media{MimeType: file.PDF, Name: "offer.pdf", Source: completion.Source{FileID: option.Some(file.ID("f-nais")), Provider: "nais"}},
			completion.Media{MimeType: file.PDF, Source: completion.Source{FileID: option.Some(file.ID("f-own")), Provider: "direct"}},
		}}},
	}

	req, err := p.buildRequest(opts)
	if err != nil {
		t.Fatal(err)
	}

	blocks := req.Messages[0].Content
	if blocks[0].Type != "image" {
		t.Fatalf("a WEBP must be an image block, got %q", blocks[0].Type)
	}
	if blocks[1].Type != "text" || !strings.Contains(blocks[1].Text, "offer.pdf") {
		t.Fatalf("a file of another provider must become a text, got %+v", blocks[1])
	}
	if blocks[2].Type != "document" || blocks[2].Source == nil || blocks[2].Source.FileID != "f-own" {
		t.Fatalf("an own file must be sent by id, got %+v", blocks[2])
	}
}

// The server blocks of an answer are marked with the provider, so that another provider never gets them replayed.
func TestCompleteMarksServerBlocks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg","type":"message","role":"assistant","model":"m","content":[` +
			`{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{"query":"nago"}},` +
			`{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[]},` +
			`{"type":"text","text":"done"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)

	p := NewProviderAt("gateway", Settings{}, Endpoint{BaseURL: srv.URL + "/v1/"}).(*anthropicProvider)
	res, err := p.completions.Complete(context.Background(), nil, completion.Options{
		Model:    "m",
		Messages: []completion.Message{{Role: completion.User, Content: []completion.Content{completion.Text{Text: "search"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range res.Message.Content[:2] {
		if b, ok := c.(completion.ServerBlock); !ok || b.Provider != "gateway" {
			t.Fatalf("a server block must carry the provider, got %#v", c)
		}
	}
}

// Anthropic itself declares the media types of its models, a gateway like the Nago AI Service does not, because it
// may route to models which read less.
func TestModelsDeclareMediaOnlyForAnthropic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-test","display_name":"Claude Test"}],"has_more":false}`))
	}))
	t.Cleanup(srv.Close)

	direct := NewProvider("direct", Settings{}).(*anthropicProvider)
	direct.cl.base = srv.URL + "/v1/"
	gateway := NewProviderAt("gateway", Settings{}, Endpoint{BaseURL: srv.URL + "/v1/"}).(*anthropicProvider)

	for m, err := range direct.completions.Models(nil) {
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(m.Media, file.WEBP) || !slices.Contains(m.Media, file.PDF) {
			t.Fatalf("Anthropic must declare images and PDFs, got %v", m.Media)
		}
	}

	for m, err := range gateway.completions.Models(nil) {
		if err != nil {
			t.Fatal(err)
		}
		if m.Media != nil {
			t.Fatalf("a gateway must declare nothing, got %v", m.Media)
		}
	}
}
