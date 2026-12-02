// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package anthropic

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/pkg/xhttp"
)

// quirk is something a model refused, see [anthropicProvider.adjust].
type quirk string

const (
	// quirkNoBudget: the model refuses thinking with a fixed budget, like every model since Opus 4.7, and gets
	// adaptive thinking with an effort instead.
	quirkNoBudget quirk = "no_budget"
	// quirkNoDisabled: the thinking of the model cannot be turned off, like Opus 5.5, Sonnet 5.5 or Fable 5.1, thus
	// it thinks as little as it can.
	quirkNoDisabled quirk = "no_disabled"
	// quirkNoEffort: the model, or a gateway, does not know the effort.
	quirkNoEffort quirk = "no_effort"
	// quirkNoSampling: the model refuses temperature and top_p, like every model since Opus 4.7.
	quirkNoSampling quirk = "no_sampling"
	// quirkNoForcedTool: the model refuses a forced tool choice, like Opus 5.5, Sonnet 5.5 or Fable 5.1, and chooses
	// itself.
	quirkNoForcedTool quirk = "no_forced_tool"
)

type quirkKey struct {
	model model.ID
	quirk quirk
}

func (p *anthropicProvider) has(m model.ID, q quirk) bool {
	_, ok := p.quirks.Load(quirkKey{model: m, quirk: q})
	return ok
}

func (p *anthropicProvider) remember(m model.ID, q quirk) {
	p.quirks.Store(quirkKey{model: m, quirk: q}, struct{}{})
}

// maxAdjustments caps how often a refused request is adjusted and repeated, see [anthropicProvider.adjust]. A
// model may refuse several options one after another.
const maxAdjustments = 6

// adjust decides, whether the API refused the request for something, which the request can do without, and reports
// whether the request should be built anew and repeated. What a model refused is remembered, so every later request
// goes without it right away; the options themselves are changed only for thinking blocks, which are bound to
// another conversation. It covers:
//   - thinking blocks, whose signature the model refuses, e.g. because the conversation was edited after them: they
//     are left out of this request, as the API documents for the recovery,
//   - adaptive thinking, which older models do not know,
//   - thinking with a budget, which the models since Opus 4.7 refuse,
//   - thinking turned off, which the newest models refuse, because they always think,
//   - the effort, which an older model or a gateway may not know,
//   - temperature and top_p, which the models since Opus 4.7 refuse,
//   - a forced tool choice, which the newest models refuse,
//   - server tools, which the organisation, the model or a gateway does not offer.
func (p *anthropicProvider) adjust(opts *completion.Options, req apiRequest, err error) bool {
	var statusErr xhttp.UnexpectedStatusCodeError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusBadRequest {
		return false
	}

	body := strings.ToLower(string(statusErr.Body))
	mentions := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(body, w) {
				return true
			}
		}
		return false
	}

	m := opts.Model
	thinking := ""
	if req.Thinking != nil {
		thinking = req.Thinking.Type
	}

	learn := func(q quirk) bool {
		if p.has(m, q) {
			return false
		}

		slog.Warn("the model refused an option, continuing without it", "model", m, "quirk", q, "err", err)
		p.remember(m, q)
		return true
	}

	switch {
	case mentions("signature") && mentions("thinking") && hasThinking(opts.Messages):
		slog.Warn("the model refused the thinking of the history, continuing without it", "model", m, "err", err)
		opts.Messages = withoutThinking(opts.Messages)
		return true

	case thinking == "adaptive" && opts.Thinking == completion.ThinkingAuto && mentions("adaptive"):
		// Older models do not support adaptive thinking; the automatic default must never break a model, which
		// worked before.
		if _, rejected := p.noAdaptiveThinking.Load(req.Model); rejected {
			return false
		}
		slog.Warn("the model refused adaptive thinking, continuing without it", "model", m)
		p.noAdaptiveThinking.Store(req.Model, true)
		return true

	case thinking == "enabled" && mentions("budget_tokens", "enabled"):
		return learn(quirkNoBudget)

	case thinking == "disabled" && mentions("disabled"):
		return learn(quirkNoDisabled)

	case req.OutputConfig != nil && mentions("effort", "output_config"):
		return learn(quirkNoEffort)

	case (req.Temperature != nil || req.TopP != nil) && mentions("temperature", "top_p", "top_k"):
		return learn(quirkNoSampling)

	case req.ToolChoice != nil && (req.ToolChoice.Type == "any" || req.ToolChoice.Type == "tool") && mentions("tool_choice"):
		return learn(quirkNoForcedTool)
	}

	// The organisation disabled a server tool, the model or a gateway in between does not offer it. The
	// conversation goes on without, instead of failing on every turn.
	kinds := rejectedServerTools(err, req.Tools)
	adjusted := false
	for _, k := range kinds {
		if !p.refusedServerTool(m, k) {
			p.noServerTools.Store(serverToolKey{model: m, kind: k}, true)
			adjusted = true
		}
	}

	if adjusted {
		slog.Warn("the model refused server tools, continuing without them", "model", m, "tools", kinds, "err", err)
	}

	return adjusted
}

// hasThinking reports whether the history carries a thinking or a redacted thinking.
func hasThinking(messages []completion.Message) bool {
	for _, msg := range messages {
		for _, c := range msg.Content {
			switch c.(type) {
			case completion.Thinking, completion.RedactedThinking:
				return true
			}
		}
	}

	return false
}

// withoutThinking returns the history without its thinking and redacted thinking; the texts and tool calls of the
// turns stay. The input is not modified.
func withoutThinking(messages []completion.Message) []completion.Message {
	out := make([]completion.Message, 0, len(messages))
	for _, msg := range messages {
		content := make([]completion.Content, 0, len(msg.Content))
		for _, c := range msg.Content {
			switch c.(type) {
			case completion.Thinking, completion.RedactedThinking:
				continue
			}
			content = append(content, c)
		}
		out = append(out, completion.Message{Role: msg.Role, Content: content})
	}

	return out
}
