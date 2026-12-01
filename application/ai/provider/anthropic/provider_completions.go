// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net/http"
	"strings"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/xhttp"
)

var _ completion.Completions = (*anthropicCompletions)(nil)

type anthropicCompletions struct {
	parent *anthropicProvider
}

func (c *anthropicCompletions) client() *Client {
	return c.parent.client()
}

func (c *anthropicCompletions) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	return c.parent.listModels(subject)
}

func (c *anthropicCompletions) Complete(ctx context.Context, subject auth.Subject, opts completion.Options) (completion.Result, error) {

	if len(opts.Messages) == 0 {
		return completion.Result{}, fmt.Errorf("messages must not be empty")
	}

	req, err := c.parent.buildRequest(opts)
	if err != nil {
		return completion.Result{}, err
	}

	resp, err := c.client().CreateMessage(ctx, req)
	if err != nil && opts.Thinking == completion.ThinkingAuto && req.Thinking != nil && isThinkingRejected(err) {
		// Older models do not support adaptive thinking. Remember that and retry without it, so the
		// automatic default never breaks a model that worked before.
		c.parent.noAdaptiveThinking.Store(req.Model, true)
		req.Thinking = nil
		resp, err = c.client().CreateMessage(ctx, req)
	}
	for attempt := 0; err != nil && attempt < len(opts.ServerTools); attempt++ {
		// The organisation disabled a tool, the model or a gateway in between does not offer it. The
		// conversation goes on without, instead of failing on every turn.
		kinds := rejectedServerTools(err, req.Tools)
		if len(kinds) == 0 {
			break
		}

		slog.Warn("the model refused server tools, continuing without them", "model", req.Model, "tools", kinds, "err", err)
		for _, k := range kinds {
			c.parent.noServerTools.Store(serverToolKey{model: opts.Model, kind: k}, true)
		}

		thinking := req.Thinking
		if req, err = c.parent.buildRequest(opts); err != nil {
			return completion.Result{}, err
		}
		req.Thinking = thinking
		resp, err = c.client().CreateMessage(ctx, req)
	}
	if err != nil {
		return completion.Result{}, err
	}

	// the server blocks are valid only here, see completion.ForProvider
	res := fromAPIResponse(resp)
	res.Message = completion.WithProvider([]completion.Message{res.Message}, string(c.parent.id))[0]

	return res, nil
}

// isThinkingRejected reports whether err is a 400 invalid_request_error complaining about adaptive thinking,
// e.g. because the model does not support it.
func isThinkingRejected(err error) bool {
	var statusErr xhttp.UnexpectedStatusCodeError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusBadRequest {
		return false
	}
	return strings.Contains(strings.ToLower(string(statusErr.Body)), "adaptive")
}

// rejectedServerTools returns the server tools of the request, which err refuses: a 400 of the API naming them,
// e.g. "web search is not enabled" or "the server tool web_search is not available on the models of …", or all
// of them, if it names a server tool without saying which.
func rejectedServerTools(err error, tools []apiTool) []completion.ServerToolKind {
	var statusErr xhttp.UnexpectedStatusCodeError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusBadRequest {
		return nil
	}

	body := strings.ToLower(string(statusErr.Body))
	var sent, named []completion.ServerToolKind
	for _, t := range tools {
		if t.Type == "" {
			continue
		}

		kind := completion.ServerToolKind(t.Name)
		sent = append(sent, kind)
		if strings.Contains(body, string(kind)) || strings.Contains(body, strings.ReplaceAll(string(kind), "_", " ")) {
			named = append(named, kind)
		}
	}

	switch {
	case len(named) > 0:
		return named
	case strings.Contains(body, "server tool") || strings.Contains(body, "server_tool"):
		return sent
	default:
		return nil
	}
}

func (c *anthropicCompletions) Stream(ctx context.Context, subject auth.Subject, opts completion.Options) iter.Seq2[completion.Delta, error] {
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

		// streaming state
		var (
			usage      completion.Usage
			stopReason completion.StopReason
			// per content block index bookkeeping for tool_use accumulation
			toolBlocks = map[int]*toolAccu{}
			aborted    bool
		)

		emit := func(d completion.Delta) bool {
			if !yield(d, nil) {
				aborted = true
				return false
			}
			return true
		}

		err = c.client().CreateMessageStream(ctx, req, func(event string, data []byte) error {
			if aborted {
				return errStopStreaming
			}

			switch event {
			case "message_start":
				var ev struct {
					Message struct {
						Usage apiUsage `json:"usage"`
					} `json:"message"`
				}
				if err := json.Unmarshal(data, &ev); err != nil {
					return err
				}
				usage.InputTokens = ev.Message.Usage.InputTokens
				usage.CacheReadTokens = ev.Message.Usage.CacheReadInputTokens
				usage.CacheWriteTokens = ev.Message.Usage.CacheCreationInputTokens

			case "content_block_start":
				var ev struct {
					Index        int        `json:"index"`
					ContentBlock apiContent `json:"content_block"`
				}
				if err := json.Unmarshal(data, &ev); err != nil {
					return err
				}
				if ev.ContentBlock.Type == "tool_use" {
					toolBlocks[ev.Index] = &toolAccu{id: ev.ContentBlock.ID, name: ev.ContentBlock.Name}
				}

			case "content_block_delta":
				var ev struct {
					Index int `json:"index"`
					Delta struct {
						Type        string `json:"type"`
						Text        string `json:"text"`
						PartialJSON string `json:"partial_json"`
						Thinking    string `json:"thinking"`
					} `json:"delta"`
				}
				if err := json.Unmarshal(data, &ev); err != nil {
					return err
				}
				switch ev.Delta.Type {
				case "text_delta":
					if ev.Delta.Text != "" {
						if !emit(completion.Delta{TextDelta: ev.Delta.Text}) {
							return errStopStreaming
						}
					}
				case "input_json_delta":
					if acc := toolBlocks[ev.Index]; acc != nil {
						acc.json += ev.Delta.PartialJSON
					}
				case "thinking_delta":
					// thinking is streamed but currently surfaced only via the final non-streaming
					// representation; ignore incremental thinking here.
				}

			case "content_block_stop":
				var ev struct {
					Index int `json:"index"`
				}
				if err := json.Unmarshal(data, &ev); err != nil {
					return err
				}
				if acc := toolBlocks[ev.Index]; acc != nil {
					args := json.RawMessage(acc.json)
					if len(args) == 0 {
						args = json.RawMessage("{}")
					}
					call := completion.ToolCall{ID: acc.id, Name: acc.name, Arguments: args}
					if !emit(completion.Delta{ToolCall: option.Some(call)}) {
						return errStopStreaming
					}
					delete(toolBlocks, ev.Index)
				}

			case "message_delta":
				var ev struct {
					Delta struct {
						StopReason string `json:"stop_reason"`
					} `json:"delta"`
					Usage struct {
						OutputTokens int `json:"output_tokens"`
					} `json:"usage"`
				}
				if err := json.Unmarshal(data, &ev); err != nil {
					return err
				}
				if ev.Delta.StopReason != "" {
					stopReason = fromAPIStopReason(ev.Delta.StopReason)
				}
				if ev.Usage.OutputTokens > 0 {
					usage.OutputTokens = ev.Usage.OutputTokens
				}

			case "error":
				return fmt.Errorf("anthropic stream error: %s", string(data))
			}

			return nil
		})

		if aborted {
			return
		}

		if err != nil {
			yield(completion.Delta{}, err)
			return
		}

		emit(completion.Delta{
			Done:       true,
			StopReason: stopReason,
			Usage:      option.Some(usage),
		})
	}
}

type toolAccu struct {
	id   string
	name string
	json string
}

// errStopStreaming is an internal sentinel used to unwind the SSE callback once the consumer stopped
// iterating. It is swallowed by the [anthropicCompletions.Stream] implementation.
var errStopStreaming = fmt.Errorf("stop streaming")
