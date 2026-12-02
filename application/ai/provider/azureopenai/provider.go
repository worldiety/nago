// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package azureopenai connects the deployments of an Azure OpenAI resource. It speaks the v1 API of Azure, which is
// the Responses and Files API of OpenAI, with the provider of the package openai, see [openai.NewProviderAt]. Azure
// differs in a few points, which this package covers:
//   - the requests authenticate with the api-key header or with a token of Microsoft Entra ID,
//   - the models are the deployments, which Azure does not list, thus the settings name them,
//   - an uploaded file has the purpose assistants, because Azure does not know user_data,
//   - a deployment reads images and PDFs, which is what Azure documents.
package azureopenai

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/provider/openai"
)

// DefaultScope is the scope of a token of the service principal, see [Settings.Scope].
const DefaultScope = "https://cognitiveservices.azure.com/.default"

// purpose is the purpose of an uploaded file, which Azure takes for the inputs of a response.
const purpose file.Purpose = "assistants"

// media are the attachments a deployment reads: images, and PDFs as their text and the images of their pages.
var media = []file.Type{file.PNG, file.JPEG, file.GIF, file.WEBP, file.PDF}

// timeout is the timeout of a request, because reasoning and web searches can take a while.
const timeout = 10 * time.Minute

// NewProvider creates a stateless provider for the deployments of an Azure OpenAI resource, see the package
// documentation. Without an endpoint, every call fails.
func NewProvider(id provider.ID, cfg Settings) provider.Provider {
	ep := openai.Endpoint{
		BaseURL: BaseURL(cfg.Endpoint),
		Purpose: purpose,
		Models:  models(cfg.Deployments),
	}

	switch {
	case strings.TrimSpace(cfg.APIKey) != "":
		ep.Header, ep.Key = "api-key", strings.TrimSpace(cfg.APIKey)
	case strings.TrimSpace(cfg.ClientID) != "":
		ep.HTTP = &http.Client{Timeout: timeout, Transport: newEntraTransport(cfg, http.DefaultTransport)}
	}

	return openai.NewProviderAt(id, openai.Settings{
		Name:        cfg.Name,
		Description: cfg.Description,
		MaxTokens:   cfg.MaxTokens,
		RPS:         cfg.RPS,
		Debug:       cfg.Debug,
	}, ep)
}

// BaseURL returns the url of the v1 API of a resource: the endpoint with the path /openai/v1, which is appended, if
// the endpoint has no path or only /openai. An empty endpoint has none.
func BaseURL(endpoint string) string {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		return ""
	}

	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}

	switch strings.TrimRight(u.Path, "/") {
	case "":
		return endpoint + "/openai/v1"
	case "/openai":
		return endpoint + "/v1"
	default:
		return endpoint
	}
}

// DeploymentNames returns the names of the deployments, which are separated by lines or commas, without blanks and
// duplicates, in their order.
func DeploymentNames(deployments string) []string {
	var names []string
	for _, name := range strings.FieldsFunc(deployments, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' }) {
		name = strings.TrimSpace(name)
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	return names
}

// models returns the deployments as models. Without a deployment, there is no model, but not nil, because then the
// provider would ask the API, which lists the models of Azure instead of the deployments.
func models(deployments string) []model.Model {
	res := []model.Model{}
	for _, name := range DeploymentNames(deployments) {
		res = append(res, model.Model{ID: model.ID(name), Name: name, Media: slices.Clone(media)})
	}

	return res
}
