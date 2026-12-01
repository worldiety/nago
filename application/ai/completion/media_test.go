// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package completion

import (
	"encoding/json"
	"errors"
	"io"
	"iter"
	"slices"
	"strings"
	"testing"

	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
)

// modelsFake lists fixed models or fails.
type modelsFake struct {
	Completions
	models []model.Model
	err    error
}

func (f modelsFake) Models(auth.Subject) iter.Seq2[model.Model, error] {
	return func(yield func(model.Model, error) bool) {
		if f.err != nil {
			yield(model.Model{}, f.err)
			return
		}

		for _, m := range f.models {
			if !yield(m, nil) {
				return
			}
		}
	}
}

// A model reads what it declares; without a declaration, or if it cannot be found, the images and PDFs apply,
// which every provider with files took before.
func TestMediaOf(t *testing.T) {
	comps := modelsFake{models: []model.Model{
		{ID: "vision", Media: []file.Type{file.PNG, file.WEBP}},
		{ID: "text", Media: []file.Type{}},
		{ID: "legacy"},
	}}

	cases := map[model.ID][]file.Type{
		"vision":  {file.PNG, file.WEBP},
		"text":    {},
		"legacy":  DefaultMedia(),
		"unknown": DefaultMedia(),
		"":        {file.PNG, file.WEBP}, // the first model is the default of the provider
	}

	for id, want := range cases {
		if got := MediaOf(nil, comps, id); !slices.Equal(got, want) {
			t.Errorf("model %q: got %v, want %v", id, got, want)
		}
	}

	if got := MediaOf(nil, modelsFake{err: errors.New("offline")}, "vision"); !slices.Equal(got, DefaultMedia()) {
		t.Errorf("a provider which cannot list its models must get the defaults, got %v", got)
	}
}

// A file tool attaches only what the model reads and marks the file with its name and provider; anything else is
// reported to the model before it is uploaded.
func TestOpenFileHonorsTheMediaOfTheModel(t *testing.T) {
	uploads := 0
	tool := Tool{OpenFile: func(auth.Subject, json.RawMessage) (OpenedFile, error) {
		return OpenedFile{Name: "report.docx", MimeType: file.DOCX, Open: func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("PK")), nil
		}}, nil
	}}
	target := openFileTarget{
		uploader: func(auth.Subject, OpenedFile) (file.ID, error) { uploads++; return "f1", nil },
		provider: "anthropic",
		accepted: func() []file.Type { return []file.Type{file.PNG, file.PDF} },
	}

	res, media := executeOpenFileCall(nil, ToolCall{ID: "c1", Name: "open"}, tool, target)
	if !res.IsError || len(media) != 0 || uploads != 0 {
		t.Fatalf("a type the model cannot read must be refused without an upload, got %+v %v %d", res, media, uploads)
	}
	if text := res.Content[0].(Text).Text; !strings.Contains(text, "application/pdf") {
		t.Fatalf("the model must learn what it can read, got %q", text)
	}

	target.accepted = func() []file.Type { return []file.Type{file.DOCX} }
	res, media = executeOpenFileCall(nil, ToolCall{ID: "c1", Name: "open"}, tool, target)
	if res.IsError || len(media) != 1 || uploads != 1 {
		t.Fatalf("an accepted type must be attached, got %+v %v", res, media)
	}
	if m := media[0].(Media); m.Name != "report.docx" || m.Source.Provider != "anthropic" {
		t.Fatalf("the file must carry its name and provider, got %+v", m)
	}
}
