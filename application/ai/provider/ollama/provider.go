// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ollama

import (
	"sync"
	"sync/atomic"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/provider"
)

var _ provider.InlineFiles = (*ollamaProvider)(nil)

type ollamaProvider struct {
	id          provider.ID
	cfg         Settings
	cl          *Client
	completions *ollamaCompletions

	// useMaxCompletionTokens selects max_completion_tokens instead of the legacy max_tokens field. It starts
	// true for api.openai.com (whose reasoning models reject max_tokens) and false for compatible servers (which
	// often know only max_tokens), and flips once a server rejects the chosen field.
	useMaxCompletionTokens atomic.Bool

	// noStreamUsage remembers that the server rejected stream_options, so usage is not requested any more.
	noStreamUsage atomic.Bool

	// media remembers the media types of a model (model id as string to []file.Type), which its capabilities tell,
	// see mediaOf.
	media sync.Map
}

// NewProvider creates a stateless provider for Ollama, which speaks its OpenAI-compatible Chat Completions API,
// selected by [Settings.BaseURL]. Ollama has no files API, thus the provider has no [provider.Provider.Files] of its
// own; it takes files inline, see [provider.InlineFiles], and the AI management keeps them. A vision model reads PNG
// and JPEG images, PDFs and other documents are refused, see [model.Model.Media].
func NewProvider(id provider.ID, cfg Settings) provider.Provider {
	return newProvider(id, cfg)
}

func newProvider(id provider.ID, cfg Settings) *ollamaProvider {
	p := &ollamaProvider{
		id:  id,
		cfg: cfg,
		cl:  NewClient(cfg.BaseURL, cfg.Token, cfg.RPS, cfg.Debug),
	}

	p.useMaxCompletionTokens.Store(p.cl.isOpenAI())
	p.completions = &ollamaCompletions{parent: p}

	return p
}

func (p *ollamaProvider) client() *Client {
	return p.cl
}

func (p *ollamaProvider) Identity() provider.ID {
	return p.id
}

func (p *ollamaProvider) Name() string {
	return p.cfg.Name
}

func (p *ollamaProvider) Description() string {
	return p.cfg.Description
}

func (p *ollamaProvider) Completions() option.Opt[completion.Completions] {
	return option.Some[completion.Completions](p.completions)
}

func (p *ollamaProvider) Files() option.Opt[provider.Files] {
	return option.None[provider.Files]()
}

// InlineFiles tells, that Ollama takes files only inline, see [provider.InlineFiles].
func (p *ollamaProvider) InlineFiles() {}
