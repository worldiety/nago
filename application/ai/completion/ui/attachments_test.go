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

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
)

// The text of a text file holds the file between a header and, if it is cut, a notice; the user sees the file.
func TestInlineText(t *testing.T) {
	txt := inlineText(stagedFile{Name: "a.svg", Mime: "image/svg+xml", Data: []byte("<svg/>")})
	if content, ok := txt.Attachment.Content(txt.Text); !ok || content != "<svg/>" || txt.Attachment.Truncated {
		t.Fatalf("unexpected attachment %+v of %q", txt.Attachment, txt.Text)
	}
	if !strings.HasPrefix(txt.Text, "--- Datei: a.svg ---\n") || txt.Display != "📎 a.svg" {
		t.Fatalf("the model must read the file with its name, got %q", txt.Text)
	}

	big := strings.Repeat("x", maxInlineUploadTextBytes+10)
	txt = inlineText(stagedFile{Name: "big.txt", Mime: file.Text, Data: []byte(big)})
	content, ok := txt.Attachment.Content(txt.Text)
	if !ok || len(content) != maxInlineUploadTextBytes || !txt.Attachment.Truncated || !strings.HasSuffix(txt.Text, "KB ---") {
		t.Fatalf("a cut file must be marked, got %d bytes, %+v", len(content), txt.Attachment)
	}
}

// The files of a user turn are part of its bubble, the images, which a tool gave the model, part of the section of
// the tool calls.
func TestRenderAttachments(t *testing.T) {
	image := completion.Media{MimeType: file.PNG, Name: "a.png", Source: completion.Source{FileID: option.Some(file.ID("f1"))}}
	h := []completion.Message{
		{Role: completion.User, Content: []completion.Content{
			image,
			inlineText(stagedFile{Name: "b.csv", Mime: file.CSV, Data: []byte("a;b")}),
			completion.Text{Text: "Was ist das?"},
		}},
		{Role: completion.Assistant, Content: []completion.Content{completion.ToolCall{ID: "c1", Name: "look"}}},
		{Role: completion.User, Content: []completion.Content{
			completion.ToolResult{ToolCallID: "c1", Content: []completion.Content{
				completion.Text{Text: "the page"},
				completion.Media{MimeType: file.PNG, Source: completion.Source{Data: []byte("png")}},
			}},
			image,
		}},
		{Role: completion.Assistant, Content: []completion.Content{completion.Text{Text: "Ein Bild."}}},
	}

	// the bubble of the user, the section of the tool call and the answer
	if views := renderHistory(nil, h, historyView{}); len(views) != 3 {
		t.Fatalf("expected 3 views, got %d", len(views))
	}

	// files without a text still make a bubble
	only := []completion.Message{{Role: completion.User, Content: []completion.Content{image}}}
	if views := renderHistory(nil, only, historyView{}); len(views) != 1 {
		t.Fatalf("expected one bubble, got %d views", len(views))
	}
}
