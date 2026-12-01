// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ollama

import (
	"context"
	"iter"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
)

// nonChatModelMarkers identify models which a /models endpoint lists but which cannot be used with the Chat
// Completions API, like embedding, speech or image models. The list is a heuristic over the well-known naming
// schemes of OpenAI and of the common local model libraries.
var nonChatModelMarkers = []string{
	"embed",
	"whisper",
	"tts",
	"transcribe",
	"dall-e",
	"gpt-image",
	"moderation",
	"realtime",
	"sora",
	"davinci-002",
	"babbage-002",
}

func isChatModel(id string) bool {
	id = strings.ToLower(id)
	for _, marker := range nonChatModelMarkers {
		if strings.Contains(id, marker) {
			return false
		}
	}
	return true
}

// listModels is the implementation of completion.Completions.Models. The models are sorted by id, and models
// which are recognizably not chat models are left out.
func (p *ollamaProvider) listModels(subject auth.Subject) iter.Seq2[model.Model, error] {
	return func(yield func(model.Model, error) bool) {
		models, err := p.client().ListModels()
		if err != nil {
			yield(model.Model{}, err)
			return
		}

		slices.SortFunc(models, func(a, b apiModel) int {
			return strings.Compare(a.ID, b.ID)
		})

		models = slices.DeleteFunc(models, func(m apiModel) bool { return m.ID == "" || !isChatModel(m.ID) })
		media := p.mediaOf(models)
		for i, m := range models {
			var desc string
			if m.OwnedBy != "" {
				desc = "owned by " + m.OwnedBy
			}

			if !yield(model.Model{ID: model.ID(m.ID), Name: m.ID, Description: desc, Media: media[i]}, nil) {
				return
			}
		}
	}
}

// visionMedia are the image types, which Ollama documents for its vision models.
var visionMedia = []file.Type{file.PNG, file.JPEG}

// maxParallelShows bounds the concurrent requests of [ollamaProvider.mediaOf].
const maxParallelShows = 8

// mediaOf returns the media types of each model, see [model.Model.Media]: a vision model reads PNG and JPEG, any other
// model no attachment at all. The capabilities come from the native API of Ollama and are remembered per model. If
// they cannot be asked, e.g. at a server without the native API, images are tried, but never PDFs, because Ollama
// does not read them.
func (p *ollamaProvider) mediaOf(models []apiModel) [][]file.Type {
	out := make([][]file.Type, len(models))
	sem := make(chan struct{}, maxParallelShows)
	var wg sync.WaitGroup
	for i, m := range models {
		if cached, ok := p.media.Load(m.ID); ok {
			out[i] = slices.Clone(cached.([]file.Type))
			continue
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			ctx, cancel := context.WithTimeout(context.Background(), showTimeout)
			defer cancel()

			// a failure is remembered as well, so that a server without the native API is not asked on every listing
			media := []file.Type{}
			capabilities, err := p.client().ShowModel(ctx, m.ID)
			switch {
			case err != nil:
				slog.Warn("cannot ask ollama for the capabilities of a model, trying images", "model", m.ID, "err", err)
				media = slices.Clone(visionMedia)
			case slices.Contains(capabilities, "vision"):
				media = slices.Clone(visionMedia)
			}

			p.media.Store(m.ID, media)
			out[i] = slices.Clone(media)
		}()
	}

	wg.Wait()
	return out
}

// showTimeout bounds a single request of the capabilities of a model.
const showTimeout = 10 * time.Second
