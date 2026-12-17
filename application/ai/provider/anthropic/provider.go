// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package anthropic

import (
	"net/http"
	"strings"
	"sync"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
)

var _ provider.Provider = (*anthropicProvider)(nil)

type anthropicProvider struct {
	id          provider.ID
	cfg         Settings
	cl          *Client
	completions *anthropicCompletions
	files       *anthropicFiles

	// noAdaptiveThinking remembers models (model.ID as string) that rejected adaptive thinking, so the
	// automatic default is not sent to them again.
	noAdaptiveThinking sync.Map

	// noServerTools remembers the server tools a model refused (model.ID and completion.ServerToolKind as
	// serverToolKey), e.g. because the organisation disabled web search, a gateway does not offer it or has no
	// search configured, so they are not sent to it again.
	noServerTools sync.Map

	// quirks remembers the options a model refused (quirkKey), so they are left out right away the next time, see
	// adjust.
	quirks sync.Map

	// media are the media types every model reads as an attachment, see [model.Model.Media]. Only Anthropic itself
	// declares them; a gateway like the Nago AI Service may route to models which read less, thus it declares
	// nothing and the defaults of the chat apply.
	media []file.Type
}

type serverToolKey struct {
	model model.ID
	kind  completion.ServerToolKind
}

func (p *anthropicProvider) refusedServerTool(m model.ID, kind completion.ServerToolKind) bool {
	_, refused := p.noServerTools.Load(serverToolKey{model: m, kind: kind})
	return refused
}

// NewProvider creates a stateless Anthropic (Claude) provider. Models, Tools, Completions and Files are
// supported; the remaining stateful capabilities (Libraries, Agents, Conversations) are intentionally
// unavailable because Anthropic's Messages API is stateless.
func NewProvider(id provider.ID, cfg Settings) provider.Provider {
	p := &anthropicProvider{
		id:    id,
		cfg:   cfg,
		cl:    NewClient(cfg.Token, cfg.Version, cfg.RPS, cfg.Debug),
		media: []file.Type{file.PNG, file.JPEG, file.GIF, file.WEBP, file.PDF},
	}

	p.completions = &anthropicCompletions{parent: p}
	p.files = &anthropicFiles{parent: p}

	return p
}

func (p *anthropicProvider) client() *Client {
	return p.cl
}

func (p *anthropicProvider) Identity() provider.ID {
	return p.id
}

func (p *anthropicProvider) Name() string {
	return p.cfg.Name
}

func (p *anthropicProvider) Description() string {
	return p.cfg.Description
}

func (p *anthropicProvider) Completions() option.Opt[completion.Completions] {
	return option.Some[completion.Completions](p.completions)
}

func (p *anthropicProvider) Files() option.Opt[provider.Files] {
	return option.Some[provider.Files](p.files)
}

// Endpoint is where a provider speaks the Messages API, if it is not Anthropic itself but a gateway that speaks the
// same API, like the Nago AI Service.
type Endpoint struct {
	// BaseURL is the url the paths of the API are appended to, including the version path, e.g.
	// https://ai.example.com/v1/.
	BaseURL string
	// HTTP authenticates the requests itself, e.g. with a token it renews. The x-api-key of the settings is then
	// replaced by whatever it sets. Its timeout does not apply to the answers of a model, which are streamed and
	// have limits of their own. Optional.
	HTTP *http.Client
}

// NewProviderAt creates a provider like [NewProvider], which speaks to the endpoint instead of Anthropic.
func NewProviderAt(id provider.ID, cfg Settings, ep Endpoint) provider.Provider {
	p := NewProvider(id, cfg).(*anthropicProvider)
	p.media = nil
	if ep.BaseURL != "" {
		p.cl.base = strings.TrimRight(ep.BaseURL, "/") + "/"
	}

	if ep.HTTP != nil {
		p.cl.c = ep.HTTP
	}

	return p
}
