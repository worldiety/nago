// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
)

var _ completion.Completions = (*openaiCompletions)(nil)

type openaiCompletions struct {
	parent *openaiProvider
}

func (c *openaiCompletions) client() *Client {
	return c.parent.client()
}

func (c *openaiCompletions) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	return c.parent.listModels(subject)
}

// maxAdjustments caps how often a refused request is adjusted and repeated, see [openaiProvider.adjustRequest]. A
// model may refuse several options one after another.
const maxAdjustments = 5

func (c *openaiCompletions) Complete(ctx context.Context, subject auth.Subject, opts completion.Options) (completion.Result, error) {
	if len(opts.Messages) == 0 {
		return completion.Result{}, fmt.Errorf("messages must not be empty")
	}

	req, err := c.parent.buildRequest(opts)
	if err != nil {
		return completion.Result{}, err
	}

	resp, err := c.client().CreateResponse(ctx, req)
	for attempt := 0; err != nil && attempt < maxAdjustments && c.parent.adjustRequest(opts.Model, req, err); attempt++ {
		if req, err = c.parent.buildRequest(opts); err != nil {
			return completion.Result{}, err
		}
		resp, err = c.client().CreateResponse(ctx, req)
	}
	if err != nil {
		return completion.Result{}, err
	}

	if resp.Status == "failed" {
		return completion.Result{}, failedError(resp)
	}

	// the server blocks and the reasoning are valid only here, see completion.ForProvider
	res := fromAPIResponse(resp, opts.Model)
	res.Message = completion.WithProvider([]completion.Message{res.Message}, string(c.parent.id))[0]

	return res, nil
}

// failedError returns the error of a failed response.
func failedError(resp apiResponse) error {
	if resp.Error != nil {
		return resp.Error.asError(http.StatusOK)
	}

	return &APIError{StatusCode: http.StatusOK, Message: "the response failed"}
}

// adjustRequest decides, whether the model refused an option of the request, which it can do without, and
// remembers it, so that the request, built anew, and every later one go without it. It reports whether the request
// should be repeated. It covers:
//   - temperature and top_p, which the reasoning models refuse,
//   - the reasoning options, which a model without reasoning refuses,
//   - the summary of the reasoning, which an organisation gets only after its verification,
//   - the efforts none and minimal, which not every reasoning model knows,
//   - the web search, which not every model offers,
//   - the limit of the calls of the built-in tools and the sources of a search, which not every service knows.
func (p *openaiProvider) adjustRequest(m model.ID, req apiRequest, err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
		return false
	}

	param := strings.ToLower(apiErr.Param)
	msg := strings.ToLower(apiErr.Message)
	unsupportedValue := apiErr.Code == "unsupported_value" || strings.Contains(msg, "unsupported value") || strings.Contains(msg, "does not support")

	q, ok := quirkOf(req, param, msg, unsupportedValue)
	if !ok || p.has(m, q) {
		return false
	}

	slog.Warn("the model refused an option, continuing without it", "model", m, "quirk", q, "err", err)
	p.remember(m, q)
	return true
}

// quirkOf returns what the model refused, if it is an option of the request, which it can do without.
func quirkOf(req apiRequest, param, msg string, unsupportedValue bool) (quirk, bool) {
	mentions := func(s string) bool { return strings.HasPrefix(param, s) || strings.Contains(msg, s) }

	switch {
	case (req.Temperature != nil || req.TopP != nil) && (mentions("temperature") || mentions("top_p")):
		return quirkNoSampling, true

	case req.MaxToolCalls > 0 && mentions("max_tool_calls"):
		return quirkNoMaxToolCalls, true

	case slices.Contains(req.Include, "web_search_call.action.sources") && mentions("include") && strings.Contains(msg, "web_search_call"):
		return quirkNoSearchSources, true

	case req.Reasoning != nil && req.Reasoning.Summary != "" && (strings.Contains(msg, "verif") || (param == "reasoning.summary" && unsupportedValue)):
		return quirkNoSummary, true

	case lowEffort(req) && mentions("reasoning.effort") && (unsupportedValue || strings.Contains(msg, "'"+req.Reasoning.Effort+"'")):
		// e.g. "Unsupported value: 'reasoning.effort' does not support 'none' with this model.", unlike a model
		// without reasoning: "Unsupported parameter: 'reasoning.effort' is not supported with this model."
		if req.Reasoning.Effort == "none" {
			return quirkNoEffortNone, true
		}
		return quirkNoEffortMinimal, true

	case req.Reasoning != nil && (mentions("reasoning") || strings.Contains(msg, "encrypted content")):
		return quirkNoReasoning, true

	case hasWebSearch(req) && (strings.Contains(msg, "web_search") || strings.Contains(msg, "web search") || (param == "tools" && !strings.Contains(msg, "function"))):
		return quirkNoWebSearch, true

	default:
		return "", false
	}
}

// lowEffort reports whether the request reasons with the effort none or minimal, which not every model knows.
func lowEffort(req apiRequest) bool {
	return req.Reasoning != nil && (req.Reasoning.Effort == "none" || req.Reasoning.Effort == "minimal")
}

func hasWebSearch(req apiRequest) bool {
	for _, t := range req.Tools {
		if _, ok := t.(apiWebSearchTool); ok {
			return true
		}
	}

	return false
}

// Stream runs the request like [openaiCompletions.Complete], but yields the text as it arrives and every function
// call once it is complete. The final delta carries the stop reason and the usage.
func (c *openaiCompletions) Stream(ctx context.Context, subject auth.Subject, opts completion.Options) iter.Seq2[completion.Delta, error] {
	return func(yield func(completion.Delta, error) bool) {
		if len(opts.Messages) == 0 {
			yield(completion.Delta{}, fmt.Errorf("messages must not be empty"))
			return
		}

		req, err := c.parent.buildRequest(opts)
		if err != nil {
			yield(completion.Delta{}, err)
			return
		}

		var (
			final   *apiResponse
			started bool
			aborted bool
		)

		emit := func(d completion.Delta) bool {
			started = true
			if !yield(d, nil) {
				aborted = true
				return false
			}
			return true
		}

		onEvent := func(event string, data []byte) error {
			if aborted {
				return errStopStreaming
			}

			switch event {
			case "response.output_text.delta":
				var ev struct {
					Delta string `json:"delta"`
				}
				if err := json.Unmarshal(data, &ev); err != nil {
					return err
				}
				if ev.Delta != "" && !emit(completion.Delta{TextDelta: ev.Delta}) {
					return errStopStreaming
				}

			case "response.output_item.done":
				var ev struct {
					Item apiOutputItem `json:"item"`
				}
				if err := json.Unmarshal(data, &ev); err != nil {
					return err
				}
				if ev.Item.Type == "function_call" && !emit(completion.Delta{ToolCall: option.Some(fromAPIFunctionCall(ev.Item))}) {
					return errStopStreaming
				}

			case "response.completed", "response.incomplete", "response.failed":
				var ev struct {
					Response apiResponse `json:"response"`
				}
				if err := json.Unmarshal(data, &ev); err != nil {
					return err
				}
				final = &ev.Response

			case "error":
				return streamError(data)
			}

			return nil
		}

		err = c.client().CreateResponseStream(ctx, req, onEvent)
		for attempt := 0; err != nil && !started && attempt < maxAdjustments && c.parent.adjustRequest(opts.Model, req, err); attempt++ {
			if req, err = c.parent.buildRequest(opts); err != nil {
				break
			}
			err = c.client().CreateResponseStream(ctx, req, onEvent)
		}

		if aborted {
			return
		}

		if err != nil {
			yield(completion.Delta{}, err)
			return
		}

		if final == nil {
			yield(completion.Delta{}, fmt.Errorf("the stream ended without a response"))
			return
		}

		if final.Status == "failed" {
			yield(completion.Delta{}, failedError(*final))
			return
		}

		res := fromAPIResponse(*final, opts.Model)
		emit(completion.Delta{Done: true, StopReason: res.StopReason, Usage: option.Some(res.Usage)})
	}
}

// streamError returns the error of an error event, whose error is flat, or nested at Azure.
func streamError(data []byte) error {
	var flat apiError
	if json.Unmarshal(data, &flat) == nil && flat.Message != "" {
		return flat.asError(http.StatusOK)
	}

	var nested struct {
		Error *apiError `json:"error"`
	}
	if json.Unmarshal(data, &nested) == nil && nested.Error != nil && nested.Error.Message != "" {
		return nested.Error.asError(http.StatusOK)
	}

	return &APIError{StatusCode: http.StatusOK, Message: truncate(string(data), 1024)}
}

// errStopStreaming is an internal sentinel used to unwind the SSE callback once the consumer stopped iterating.
var errStopStreaming = fmt.Errorf("stop streaming")
