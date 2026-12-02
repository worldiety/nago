// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"sync"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
)

var _ provider.Provider = (*openaiProvider)(nil)

type openaiProvider struct {
	id          provider.ID
	cfg         Settings
	cl          *Client
	completions *openaiCompletions
	files       *openaiFiles

	// purpose is the purpose of an uploaded file, unless the caller sets one, see [file.CreateOptions.Purpose].
	purpose file.Purpose

	// quirks remembers what a model refused (quirkKey), so the request is adjusted right away the next time,
	// see adjustRequest.
	quirks sync.Map

	now func() time.Time
}

// quirk is something a model refused, see [openaiProvider.adjustRequest].
type quirk string

const (
	// quirkNoSampling: the model rejects temperature and top_p, like the reasoning models.
	quirkNoSampling quirk = "no_sampling"
	// quirkNoReasoning: the model rejects the reasoning options, because it does not reason.
	quirkNoReasoning quirk = "no_reasoning"
	// quirkNoSummary: the model, or the organisation, gets no summaries of the reasoning, e.g. because the
	// organisation is not verified.
	quirkNoSummary quirk = "no_summary"
	// quirkNoEffortNone, quirkNoEffortMinimal: the model does not know these efforts, see thinkingOff.
	quirkNoEffortNone    quirk = "no_effort_none"
	quirkNoEffortMinimal quirk = "no_effort_minimal"
	// quirkNoWebSearch: the model, or the organisation, has no web search.
	quirkNoWebSearch quirk = "no_web_search"
)

type quirkKey struct {
	model model.ID
	quirk quirk
}

func (p *openaiProvider) has(m model.ID, q quirk) bool {
	_, ok := p.quirks.Load(quirkKey{model: m, quirk: q})
	return ok
}

func (p *openaiProvider) remember(m model.ID, q quirk) {
	p.quirks.Store(quirkKey{model: m, quirk: q}, struct{}{})
}

// NewProvider creates a stateless provider for OpenAI, which speaks the Responses API with store set to false, so
// OpenAI keeps neither the requests nor the answers; the encrypted reasoning travels with the history instead.
// Attachments are uploaded to the Files API of OpenAI, images are read as images, PDFs as text and page images,
// Office and text files as text. The model may search the web and open the pages it found, see
// [completion.WebSearch]. The provider has no other stateful capabilities.
func NewProvider(id provider.ID, cfg Settings) provider.Provider {
	return newProvider(id, cfg, NewClient(cfg.BaseURL, cfg.Token, cfg.RPS, cfg.Debug))
}

func newProvider(id provider.ID, cfg Settings, cl *Client) *openaiProvider {
	p := &openaiProvider{
		id:      id,
		cfg:     cfg,
		cl:      cl,
		purpose: file.PurposeUserData,
		now:     time.Now,
	}

	p.completions = &openaiCompletions{parent: p}
	p.files = &openaiFiles{parent: p}

	return p
}

func (p *openaiProvider) client() *Client {
	return p.cl
}

func (p *openaiProvider) Identity() provider.ID {
	return p.id
}

func (p *openaiProvider) Name() string {
	return p.cfg.Name
}

func (p *openaiProvider) Description() string {
	return p.cfg.Description
}

func (p *openaiProvider) Completions() option.Opt[completion.Completions] {
	return option.Some[completion.Completions](p.completions)
}

func (p *openaiProvider) Files() option.Opt[provider.Files] {
	return option.Some[provider.Files](p.files)
}
