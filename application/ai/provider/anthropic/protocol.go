// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"time"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/pkg/xhttp"
)

const (
	// defaultBaseURL is the public Anthropic API endpoint.
	defaultBaseURL = "https://api.anthropic.com/v1/"
	// defaultVersion is the value of the required anthropic-version header. See
	// https://docs.anthropic.com/en/api/versioning.
	defaultVersion = "2023-06-01"
	// defaultMaxTokens is used whenever neither the request nor the settings provide a value. The Anthropic
	// Messages API requires max_tokens to be set. We default fairly high so agentic turns with many
	// (parallel) tool_use blocks are not truncated (stop_reason == max_tokens), which would otherwise leave
	// a tool_use without a matching tool_result. Older models (claude-3-opus/haiku) cap output at 4096;
	// for those set Settings.MaxTokens explicitly. Thinking tokens count against this budget, so it must
	// leave room for reasoning plus the actual answer.
	defaultMaxTokens = 32000
)

// Client is a minimal, dependency-free Anthropic API client implemented directly on top of [xhttp].
// It intentionally does not use the official anthropic-sdk-go to avoid pulling in unaudited transitive
// dependencies.
type Client struct {
	c       *http.Client
	token   string
	base    string
	version string
	retry   int
	debug   bool
	// timeout bounds every request but the messages, which are streamed
	timeout time.Duration
	// idle and total bound the stream of an answer, see [streamIdleTimeout] and [streamTotalTimeout]
	idle  time.Duration
	total time.Duration
	group *xhttp.RequestGroup
}

// NewClient creates a new Anthropic client. version may be empty to use [defaultVersion]. rps <= 0 disables
// the client side rate limiter.
func NewClient(token, version string, rps int, debug bool) *Client {
	if version == "" {
		version = defaultVersion
	}

	timeout := 10 * time.Minute // large files can take a while

	return &Client{
		c:       &http.Client{Timeout: timeout},
		base:    defaultBaseURL,
		token:   token,
		version: version,
		retry:   2,
		debug:   debug,
		timeout: timeout,
		idle:    streamIdleTimeout,
		total:   streamTotalTimeout,
		group:   xhttp.NewRequestGroup().DebugLog(debug).RateLimit(rps),
	}
}

func (c *Client) newReq() *xhttp.Request {
	return xhttp.NewRequest().
		Client(c.c).
		BaseURL(c.base).
		Retry(c.retry).
		Timeout(c.timeout).
		Group(c.group).
		Header("x-api-key", c.token).
		Header("anthropic-version", c.version)
}

// mapErr translates transport errors into the provider's defined error set, e.g. HTTP 429 to
// [provider.TooManyRequests] and the HTTP 400 "prompt is too long" overflow to
// [completion.ContextWindowError].
func mapErr(err error) error {
	if err == nil {
		return nil
	}

	var statusErr xhttp.UnexpectedStatusCodeError
	if errors.As(err, &statusErr) {
		switch statusErr.StatusCode {
		case http.StatusTooManyRequests:
			return provider.TooManyRequests
		case http.StatusBadRequest:
			if cwe, ok := parseContextWindowError(statusErr.Body); ok {
				return cwe
			}
		}
	}

	return err
}

// promptTooLongRe matches the Anthropic overflow message, e.g.
// "prompt is too long: 215534 tokens > 200000 maximum". The numbers are optional from our perspective; only
// the "prompt is too long" marker is required to classify the error.
var promptTooLongRe = regexp.MustCompile(`prompt is too long(?:: (\d+) tokens > (\d+) maximum)?`)

// parseContextWindowError detects Anthropic's context window overflow in a 400 response body and extracts the
// reported token count and limit when present.
func parseContextWindowError(body []byte) (completion.ContextWindowError, bool) {
	m := promptTooLongRe.FindSubmatch(body)
	if m == nil {
		return completion.ContextWindowError{}, false
	}

	var cwe completion.ContextWindowError
	if len(m[1]) > 0 {
		cwe.Tokens, _ = strconv.Atoi(string(m[1]))
	}
	if len(m[2]) > 0 {
		cwe.Limit, _ = strconv.Atoi(string(m[2]))
	}

	return cwe, true
}

// ----- wire protocol types -----

// apiCacheControl marks a content block as a prompt-cache breakpoint. Everything in the request prefix up to
// and including the marked block becomes cacheable on Anthropic's servers. See
// https://docs.anthropic.com/en/docs/build-with-claude/prompt-caching.
type apiCacheControl struct {
	Type string `json:"type"`          // always "ephemeral"
	TTL  string `json:"ttl,omitempty"` // "5m" (default) | "1h"
}

type apiRequest struct {
	Model         string            `json:"model"`
	MaxTokens     int               `json:"max_tokens"`
	System        []apiContent      `json:"system,omitempty"`
	Messages      []apiMessage      `json:"messages"`
	Tools         []apiTool         `json:"tools,omitempty"`
	ToolChoice    *apiToolChoice    `json:"tool_choice,omitempty"`
	Temperature   *float64          `json:"temperature,omitempty"`
	TopP          *float64          `json:"top_p,omitempty"`
	StopSequences []string          `json:"stop_sequences,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	Thinking      *apiThinking      `json:"thinking,omitempty"`
	OutputConfig  *apiOutputConfig  `json:"output_config,omitempty"`
	Stream        bool              `json:"stream,omitempty"`
}

// apiOutputConfig controls the output, e.g. {"effort":"low"}: how much the model thinks and acts.
type apiOutputConfig struct {
	Effort string `json:"effort,omitempty"`
}

// apiThinking configures extended thinking: {"type":"adaptive"}, {"type":"disabled"} or
// {"type":"enabled","budget_tokens":N}.
type apiThinking struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens,omitempty"`
}

type apiMessage struct {
	Role    string       `json:"role"`
	Content []apiContent `json:"content"`
}

// apiContent is the polymorphic content block used for both requests and responses. Only the fields
// relevant for the respective Type are populated.
//
// It carries a custom [apiContent.MarshalJSON] because the struct tags alone cannot express the
// Anthropic schema correctly: the API became stricter and requires the "thinking" (and "signature")
// fields to be present on every thinking block, even when the reasoning text is empty. Relying on
// "omitempty" silently dropped an empty "thinking" field and produced
// `messages[i].content[j].thinking.thinking: Field required`. The custom marshaller therefore emits
// exactly the fields that belong to the respective Type.
type apiContent struct {
	Type string `json:"type"`

	// type == "text"
	Text string `json:"text,omitempty"`

	// type == "thinking"
	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`

	// type == "redacted_thinking"
	Data string `json:"data,omitempty"`

	// type == "image" | "document"
	Source *apiSource `json:"source,omitempty"`

	// type == "tool_use"
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// type == "tool_result"
	ToolUseID string       `json:"tool_use_id,omitempty"`
	Content   []apiContent `json:"content,omitempty"`
	IsError   bool         `json:"is_error,omitempty"`

	// type == "text": the sources of a server tool the text is attributed to, kept as sent.
	Citations json.RawMessage `json:"citations,omitempty"`

	// CacheControl, when set, marks this block as a prompt-cache breakpoint.
	CacheControl *apiCacheControl `json:"cache_control,omitempty"`

	// Raw is the block of a server tool exactly as the API sent it, see [isServerBlock]. Such a block is sent
	// back as it is.
	Raw json.RawMessage `json:"-"`
}

// isServerBlock reports whether a block of the given type is none of those this client builds itself, e.g. a
// server_tool_use or web_search_tool_result block. The API validates them on the way back, so they are kept
// raw and replayed unchanged, including types this client does not know yet.
func isServerBlock(typ string) bool {
	switch typ {
	case "text", "thinking", "redacted_thinking", "image", "document", "tool_use", "tool_result":
		return false
	default:
		return true
	}
}

// UnmarshalJSON decodes the blocks this client builds itself and keeps any other one raw, see [isServerBlock].
// The content of a server block may be an object instead of a list, which the struct could not hold.
func (c *apiContent) UnmarshalJSON(data []byte) error {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}

	if isServerBlock(head.Type) {
		*c = apiContent{Type: head.Type, Raw: append(json.RawMessage(nil), data...)}
		return nil
	}

	type plain apiContent // without the methods, to avoid the recursion
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}

	*c = apiContent(p)
	return nil
}

// MarshalJSON renders the content block with only the fields relevant to its Type. This is required
// because Anthropic's Messages API validates each block against a per-type schema and now (a) demands
// that thinking blocks always carry their "thinking" and "signature" fields — even when the reasoning
// text is empty — and (b) rejects unrelated/empty sibling fields. A plain struct with "omitempty" tags
// cannot satisfy both constraints with a single shared struct, so we assemble the payload explicitly.
func (c apiContent) MarshalJSON() ([]byte, error) {
	if len(c.Raw) > 0 && isServerBlock(c.Type) {
		return c.Raw, nil
	}

	m := map[string]any{"type": c.Type}

	switch c.Type {
	case "text":
		m["text"] = c.Text
		if len(c.Citations) > 0 {
			m["citations"] = c.Citations
		}
	case "thinking":
		// thinking and signature are mandatory for thinking blocks; never drop them.
		m["thinking"] = c.Thinking
		m["signature"] = c.Signature
	case "redacted_thinking":
		m["data"] = c.Data
	case "image", "document":
		m["source"] = c.Source
	case "tool_use":
		m["id"] = c.ID
		m["name"] = c.Name
		input := c.Input
		if len(input) == 0 {
			input = json.RawMessage("{}")
		}
		m["input"] = input
	case "tool_result":
		m["tool_use_id"] = c.ToolUseID
		if c.Content != nil {
			m["content"] = c.Content
		}
		if c.IsError {
			m["is_error"] = true
		}
	default:
		// Unknown/forward-compatible block types: fall back to the non-empty known fields so we never
		// emit something the validator is guaranteed to reject.
		if c.Text != "" {
			m["text"] = c.Text
		}
	}

	if c.CacheControl != nil && isCacheableBlock(c.Type) {
		m["cache_control"] = c.CacheControl
	}

	return json.Marshal(m)
}

type apiSource struct {
	Type      string `json:"type"` // "base64" | "url" | "file"
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
	FileID    string `json:"file_id,omitempty"`
}

// apiTool is a tool definition: a custom tool with its input schema or, if Type is set, a server tool like
// web_search_20250305 with its options.
type apiTool struct {
	Type         string           `json:"type,omitempty"`
	Name         string           `json:"name"`
	Description  string           `json:"description,omitempty"`
	InputSchema  json.RawMessage  `json:"input_schema,omitempty"`
	CacheControl *apiCacheControl `json:"cache_control,omitempty"`

	// server tools
	MaxUses          int      `json:"max_uses,omitempty"`
	AllowedDomains   []string `json:"allowed_domains,omitempty"`
	BlockedDomains   []string `json:"blocked_domains,omitempty"`
	MaxContentTokens int      `json:"max_content_tokens,omitempty"`
}

// MarshalJSON keeps the input schema of a custom tool, which the API requires even if it is empty.
func (t apiTool) MarshalJSON() ([]byte, error) {
	type plain apiTool
	if t.Type == "" && len(t.InputSchema) == 0 {
		t.InputSchema = json.RawMessage(`{"type":"object"}`)
	}
	return json.Marshal(plain(t))
}

type apiToolChoice struct {
	Type string `json:"type"` // "auto" | "any" | "tool" | "none"
	Name string `json:"name,omitempty"`
}

type apiResponse struct {
	ID         string       `json:"id"`
	Type       string       `json:"type"`
	Role       string       `json:"role"`
	Model      string       `json:"model"`
	Content    []apiContent `json:"content"`
	StopReason string       `json:"stop_reason"`
	Usage      apiUsage     `json:"usage"`
}

type apiUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	ServerToolUse            struct {
		WebSearchRequests int `json:"web_search_requests"`
		WebFetchRequests  int `json:"web_fetch_requests"`
	} `json:"server_tool_use"`
}

type apiModel struct {
	Type        string `json:"type"`
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	CreatedAt   string `json:"created_at"`
}

const (
	// maxResponseBytes bounds a complete answer. Pages and PDFs a server tool fetched are part of it.
	maxResponseBytes = 64 * 1024 * 1024
	// maxStreamBytes bounds the stream of an answer, where every few characters come with an event around them.
	maxStreamBytes = 2 * maxResponseBytes
)

// CreateMessage performs a blocking, stateless Messages API call and returns the complete answer. Cancelling ctx
// aborts the request. The answer is streamed from the API, because a connection on which nothing happens until a
// long answer is complete, gets lost or runs into a timeout, see [streamIdleTimeout] and [streamTotalTimeout]. An
// answer which does not arrive completely is an error.
func (c *Client) CreateMessage(ctx context.Context, req apiRequest) (apiResponse, error) {
	var a answer
	if err := c.postMessages(ctx, req, a.read); err != nil {
		return apiResponse{}, err
	}

	if c.debug {
		if buf, err := json.Marshal(a.resp); err == nil {
			slog.Info("received the streamed answer", "body", string(buf))
		}
	}

	return a.resp, nil
}

// ListModels returns the models available for the configured token.
func (c *Client) ListModels() ([]apiModel, error) {
	var resp struct {
		Data []apiModel `json:"data"`
	}

	err := c.newReq().
		URL("models").
		Query("limit", "1000").
		Assert2xx(true).
		ToJSON(&resp).
		ToLimit(1024 * 1024).
		Get()

	return resp.Data, mapErr(err)
}

// filesAPIBeta is the required beta header value that opts a request into the Anthropic Files API.
// See https://docs.anthropic.com/en/docs/build-with-claude/files.
const filesAPIBeta = "files-api-2025-04-14"

// requestUsesFileSource reports whether any content block in the request references an uploaded file by id
// (source.type == "file"). Such requests must carry the Files API beta header; requests that only use inline
// base64/url sources must not, to avoid opting into an unrelated beta unnecessarily. Nested tool_result
// content is inspected too.
func requestUsesFileSource(req apiRequest) bool {
	var anyBlock func(blocks []apiContent) bool
	anyBlock = func(blocks []apiContent) bool {
		for _, b := range blocks {
			if b.Source != nil && b.Source.Type == "file" {
				return true
			}
			if len(b.Content) > 0 && anyBlock(b.Content) {
				return true
			}
		}
		return false
	}

	for _, m := range req.Messages {
		if anyBlock(m.Content) {
			return true
		}
	}
	return false
}

// apiFileMetadata is the wire representation of a file object returned by the Files API.
type apiFileMetadata struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	FileName     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	CreatedAt    string `json:"created_at"`
	Downloadable bool   `json:"downloadable"`
}

// UploadFile uploads a file via multipart/form-data to POST /v1/files and returns its metadata. The bytes
// travel outbound to Anthropic exactly once; afterwards the returned id is referenced by callers instead of
// re-sending the content.
func (c *Client) UploadFile(name, mimeType string, r io.Reader) (apiFileMetadata, error) {
	var resp apiFileMetadata

	// Buffer the multipart body so it can be rebuilt on retry (the source reader is not rewindable).
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, name))
	if mimeType != "" {
		hdr.Set("Content-Type", mimeType)
	}
	part, err := mw.CreatePart(hdr)
	if err != nil {
		return apiFileMetadata{}, err
	}
	if _, err := io.Copy(part, r); err != nil {
		return apiFileMetadata{}, err
	}
	if err := mw.Close(); err != nil {
		return apiFileMetadata{}, err
	}
	body := buf.Bytes()

	err = c.newReq().
		URL("files").
		Header("anthropic-beta", filesAPIBeta).
		Header("Content-Type", mw.FormDataContentType()).
		Body(func() (io.Reader, error) { return bytes.NewReader(body), nil }).
		Assert2xx(true).
		ToJSON(&resp).
		ToLimit(1024 * 1024).
		Post()

	return resp, mapErr(err)
}

// ListFiles returns one page of file metadata (up to 1000 entries) from GET /v1/files.
func (c *Client) ListFiles() ([]apiFileMetadata, error) {
	var resp struct {
		Data []apiFileMetadata `json:"data"`
	}

	err := c.newReq().
		URL("files").
		Header("anthropic-beta", filesAPIBeta).
		Query("limit", "1000").
		Assert2xx(true).
		ToJSON(&resp).
		ToLimit(4 * 1024 * 1024).
		Get()

	return resp.Data, mapErr(err)
}

// GetFileMetadata returns the metadata for a single file from GET /v1/files/{id}.
func (c *Client) GetFileMetadata(id string) (apiFileMetadata, error) {
	var resp apiFileMetadata

	err := c.newReq().
		URL("files/"+url.PathEscape(id)).
		Header("anthropic-beta", filesAPIBeta).
		Assert2xx(true).
		ToJSON(&resp).
		ToLimit(1024 * 1024).
		Get()

	return resp, mapErr(err)
}

// DeleteFile removes a file via DELETE /v1/files/{id}. A file which does not exist (anymore) is reported as
// [os.ErrNotExist].
func (c *Client) DeleteFile(id string) error {
	err := c.newReq().
		URL("files/"+url.PathEscape(id)).
		Header("anthropic-beta", filesAPIBeta).
		Assert2xx(true).
		Delete()

	var statusErr xhttp.UnexpectedStatusCodeError
	if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusNotFound {
		return fmt.Errorf("file %s: %w", id, os.ErrNotExist)
	}

	return mapErr(err)
}

// DownloadFile streams the raw bytes of a file from GET /v1/files/{id}/content. Anthropic only permits this
// for API-generated files; user-uploaded files respond with a 400 "File is not downloadable". The returned
// reader must be closed by the caller.
func (c *Client) DownloadFile(id string) (io.ReadCloser, error) {
	var out io.ReadCloser
	err := c.newReq().
		URL("files/"+url.PathEscape(id)+"/content").
		Header("anthropic-beta", filesAPIBeta).
		Assert2xx(true).
		ToCloser(func(rc io.ReadCloser) { out = rc }).
		Get()
	if err != nil {
		return nil, mapFilesErr(err)
	}

	return out, nil
}

// mapFilesErr augments [mapErr] with the Files API specific "not downloadable" case: user-uploaded files
// cannot be downloaded and are reported by Anthropic as a 400 which we translate to [file.ErrNotDownloadable].
func mapFilesErr(err error) error {
	if err == nil {
		return nil
	}

	var statusErr xhttp.UnexpectedStatusCodeError
	if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusBadRequest {
		if notDownloadableRe.Match(statusErr.Body) {
			return file.ErrNotDownloadable
		}
	}

	return mapErr(err)
}

// notDownloadableRe matches Anthropic's "File is not downloadable" 400 message for user-uploaded files.
var notDownloadableRe = regexp.MustCompile(`(?i)not downloadable`)
