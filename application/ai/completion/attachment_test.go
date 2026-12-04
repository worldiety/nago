// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package completion

import (
	"encoding/json"
	"reflect"
	"testing"

	"go.wdy.de/nago/application/ai/file"
)

// The file, for which a text stands in, survives the session, and a text stored before the field existed reads as
// a text without file.
func TestTextAttachmentRoundtrip(t *testing.T) {
	in := Message{Role: User, Content: []Content{
		Text{Text: "--- Datei: a.svg ---\n<svg/>", Display: "📎 a.svg", Attachment: TextAttachment{Name: "a.svg", MimeType: "image/svg+xml", Start: 20, End: 26}},
		Text{Text: "plain"},
	}}

	buf, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}

	var out Message
	if err := json.Unmarshal(buf, &out); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(in, out) {
		t.Fatalf("roundtrip mismatch\nin:  %#v\nout: %#v", in, out)
	}

	var old Message
	if err := json.Unmarshal([]byte(`{"role":"user","content":[{"type":"text","text":"x","display":"📎 a.csv"}]}`), &old); err != nil {
		t.Fatal(err)
	}
	if !old.Content[0].(Text).Attachment.IsZero() {
		t.Fatal("an old text must stand in for no file")
	}
}

// Content returns the file within the text and refuses offsets, which do not fit.
func TestTextAttachmentContent(t *testing.T) {
	text := "--- Datei: a.csv ---\na;b\n"
	a := TextAttachment{Name: "a.csv", MimeType: file.CSV, Start: 21, End: len(text)}
	if got, ok := a.Content(text); !ok || got != "a;b\n" {
		t.Fatalf("unexpected content %q", got)
	}

	for _, bad := range []TextAttachment{
		{},
		{Name: "a.csv", Start: -1, End: 2},
		{Name: "a.csv", Start: 5, End: 2},
		{Name: "a.csv", Start: 0, End: len(text) + 1},
	} {
		if _, ok := bad.Content(text); ok {
			t.Fatalf("offsets %+v must not fit", bad)
		}
	}
}
