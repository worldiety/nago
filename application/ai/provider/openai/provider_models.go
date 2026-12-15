// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"iter"
	"slices"
	"strings"
	"time"

	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
)

// nonResponseModelMarkers identify models, which the models endpoint lists but which cannot answer through the
// Responses API: embedding, speech, translation, image, moderation and realtime models, the search models of the Chat
// Completions API, the legacy completion models, and the models, which insist on a tool set of their own, like deep
// research or computer use, or which serve a special purpose.
var nonResponseModelMarkers = []string{
	"embed",
	"whisper",
	"tts",
	"transcribe",
	"-asr",
	"translate",
	"audio",
	"realtime",
	"live",
	"dall-e",
	"image",
	"sora",
	"moderation",
	"search",
	"instruct",
	"davinci",
	"babbage",
	"deep-research",
	"computer-use",
	"codex-mini",
	"-cyber",
	"rosalind",
}

func isResponseModel(id string) bool {
	id = strings.ToLower(id)
	for _, marker := range nonResponseModelMarkers {
		if strings.Contains(id, marker) {
			return false
		}
	}
	return true
}

// documentMedia are the attachments, which a model with vision reads: images as images, a PDF as its text and the
// images of its pages, Office documents as their text. Text files are not among them, the chat puts their text
// into the conversation instead.
var documentMedia = []file.Type{file.PNG, file.JPEG, file.GIF, file.WEBP, file.PDF, file.DOCX, file.PPTX, file.XLSX}

// blindModelPrefixes identify the models without vision, which read no attachment at all.
var blindModelPrefixes = []string{"gpt-3.5", "o1-mini", "o3-mini", "gpt-4-0", "gpt-4-1106", "gpt-4-32k"}

// mediaOf returns the attachments a model reads, see [model.Model.Media].
func mediaOf(id string) []file.Type {
	id = strings.ToLower(id)
	if id == "gpt-4" || slices.ContainsFunc(blindModelPrefixes, func(prefix string) bool { return strings.HasPrefix(id, prefix) }) {
		return []file.Type{}
	}

	return slices.Clone(documentMedia)
}

// listModels is the implementation of completion.Completions.Models: the models of the endpoint, see
// [Endpoint.Models], or else those of the API, sorted by id, without the models, which recognizably cannot answer
// through the Responses API or are shut down.
func (p *openaiProvider) listModels(subject auth.Subject) iter.Seq2[model.Model, error] {
	return func(yield func(model.Model, error) bool) {
		if p.models != nil {
			for _, m := range p.models {
				m.Media = slices.Clone(m.Media)
				if !yield(m, nil) {
					return
				}
			}

			return
		}

		models, err := p.client().ListModels()
		if err != nil {
			yield(model.Model{}, err)
			return
		}

		slices.SortFunc(models, func(a, b apiModel) int { return strings.Compare(a.ID, b.ID) })

		today := p.now().UTC().Format(time.DateOnly)
		for _, m := range models {
			if !isResponseModel(m.ID) || (m.ShutdownDate != "" && m.ShutdownDate <= today) {
				continue
			}

			if !yield(model.Model{ID: model.ID(m.ID), Name: m.ID, Media: mediaOf(m.ID)}, nil) {
				return
			}
		}
	}
}
