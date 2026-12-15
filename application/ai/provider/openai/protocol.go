// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/pkg/xhttp"
)

// DefaultBaseURL is the endpoint of OpenAI, used whenever [Settings.BaseURL] is empty.
const DefaultBaseURL = "https://api.openai.com/v1"

// Client is a minimal, dependency-free client for the Responses, Files, Models and Transcriptions API of OpenAI,
// implemented directly on top of [xhttp]. It intentionally does not use the official openai-go SDK, to avoid pulling in
// unaudited transitive dependencies.
type Client struct {
	c       *http.Client
	base    string
	header  string
	value   string
	retry   int
	timeout time.Duration
	group   *xhttp.RequestGroup
}

// NewClient creates a client, which authenticates with the token as Bearer token. An empty baseURL selects
// [DefaultBaseURL]. rps <= 0 disables the client side rate limiter.
func NewClient(baseURL, token string, rps int, debug bool) *Client {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}

	timeout := 10 * time.Minute // reasoning and web searches can take a while

	cl := &Client{
		c:       &http.Client{Timeout: timeout},
		base:    strings.TrimRight(baseURL, "/") + "/",
		retry:   2,
		timeout: timeout,
		group:   xhttp.NewRequestGroup().DebugLog(debug).RateLimit(rps),
	}

	if token = strings.TrimSpace(token); token != "" {
		cl.header, cl.value = "Authorization", "Bearer "+token
	}

	return cl
}

// errNoEndpoint is the error of every call of a client without an endpoint, see [NewProviderAt].
var errNoEndpoint = errors.New("the provider has no endpoint")

// ready returns an error, if the client has no endpoint to call.
func (c *Client) ready() error {
	if c.base == "" {
		return errNoEndpoint
	}

	return nil
}

func (c *Client) newReq() *xhttp.Request {
	r := xhttp.NewRequest().
		Client(c.c).
		BaseURL(c.base).
		Retry(c.retry).
		Timeout(c.timeout).
		Group(c.group)

	if c.header != "" {
		r = r.Header(c.header, c.value)
	}

	return r
}

// CreateResponse performs a blocking POST /responses call. Cancelling ctx aborts the request.
func (c *Client) CreateResponse(ctx context.Context, req apiRequest) (apiResponse, error) {
	if err := c.ready(); err != nil {
		return apiResponse{}, err
	}

	req.Stream = false

	var resp apiResponse
	err := c.newReq().
		Context(ctx).
		URL("responses").
		Assert2xx(true).
		BodyJSON(req).
		ToJSON(&resp).
		ToLimit(32 * 1024 * 1024).
		Post()
	if err != nil {
		return resp, mapErr(err)
	}

	if resp.Error != nil {
		return resp, resp.Error.asError(http.StatusOK)
	}

	return resp, nil
}

// CreateResponseStream performs a streaming POST /responses call. onEvent is invoked synchronously for every
// server-sent event with its type and its JSON payload. Cancelling ctx aborts the request, including a response
// which is still streaming.
func (c *Client) CreateResponseStream(ctx context.Context, req apiRequest, onEvent func(event string, data []byte) error) error {
	if err := c.ready(); err != nil {
		return err
	}

	req.Stream = true

	var cbErr error
	err := c.newReq().
		Context(ctx).
		URL("responses").
		Assert2xx(true).
		BodyJSON(req).
		Header("Accept", "text/event-stream").
		ToCloser(func(rc io.ReadCloser) {
			defer func() { _ = rc.Close() }()
			cbErr = parseSSE(rc, onEvent)
		}).
		Post()
	if err != nil {
		return mapErr(err)
	}

	if cbErr != nil && ctx.Err() != nil {
		// A cancelled context surfaces as a read error of the body; report the cause instead.
		return fmt.Errorf("%w: %w", ctx.Err(), cbErr)
	}

	return cbErr
}

// ListModels returns the models from GET /models.
func (c *Client) ListModels() ([]apiModel, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}

	var resp struct {
		Data []apiModel `json:"data"`
	}

	err := c.newReq().
		URL("models").
		Assert2xx(true).
		ToJSON(&resp).
		ToLimit(4 * 1024 * 1024).
		Get()

	return resp.Data, mapErr(err)
}

// UploadFile uploads a file with POST /files.
func (c *Client) UploadFile(name, mimeType, purpose string, r io.Reader) (apiFile, error) {
	if err := c.ready(); err != nil {
		return apiFile{}, err
	}

	// Buffer the multipart body so it can be rebuilt on retry (the source reader is not rewindable).
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("purpose", purpose); err != nil {
		return apiFile{}, err
	}

	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, name))
	if mimeType != "" {
		hdr.Set("Content-Type", mimeType)
	}
	part, err := mw.CreatePart(hdr)
	if err != nil {
		return apiFile{}, err
	}
	if _, err := io.Copy(part, r); err != nil {
		return apiFile{}, err
	}
	if err := mw.Close(); err != nil {
		return apiFile{}, err
	}
	body := buf.Bytes()

	var resp apiFile
	err = c.newReq().
		URL("files").
		Header("Content-Type", mw.FormDataContentType()).
		Body(func() (io.Reader, error) { return bytes.NewReader(body), nil }).
		Assert2xx(true).
		ToJSON(&resp).
		ToLimit(1024 * 1024).
		Post()

	return resp, mapErr(err)
}

// CreateTranscription sends a recording with POST /audio/transcriptions and returns its text. Cancelling ctx aborts
// the request.
func (c *Client) CreateTranscription(ctx context.Context, fields []formField, name, mimeType string, audio []byte) (apiTranscription, error) {
	if err := c.ready(); err != nil {
		return apiTranscription{}, err
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		if err := mw.WriteField(f.name, f.value); err != nil {
			return apiTranscription{}, err
		}
	}

	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", multipart.FileContentDisposition("file", name))
	if mimeType != "" {
		hdr.Set("Content-Type", mimeType)
	}
	part, err := mw.CreatePart(hdr)
	if err != nil {
		return apiTranscription{}, err
	}
	if _, err := part.Write(audio); err != nil {
		return apiTranscription{}, err
	}
	if err := mw.Close(); err != nil {
		return apiTranscription{}, err
	}
	body := buf.Bytes()

	var resp apiTranscription
	err = c.newReq().
		Context(ctx).
		URL("audio/transcriptions").
		Header("Content-Type", mw.FormDataContentType()).
		Body(func() (io.Reader, error) { return bytes.NewReader(body), nil }).
		Assert2xx(true).
		ToJSON(&resp).
		ToLimit(32 * 1024 * 1024).
		Post()

	return resp, mapErr(err)
}

// listFilesPage is the size of a page of [Client.ListFiles].
const listFilesPage = 1000

// ListFiles returns the files of the purpose from GET /files, page by page. An empty purpose lists all files.
func (c *Client) ListFiles(purpose string, yield func(apiFile) bool) error {
	if err := c.ready(); err != nil {
		return err
	}

	after := ""
	for {
		var resp struct {
			Data    []apiFile `json:"data"`
			HasMore bool      `json:"has_more"`
		}

		r := c.newReq().
			URL("files").
			Query("limit", strconv.Itoa(listFilesPage)).
			Query("order", "asc")
		if purpose != "" {
			r = r.Query("purpose", purpose)
		}
		if after != "" {
			r = r.Query("after", after)
		}

		if err := r.Assert2xx(true).ToJSON(&resp).ToLimit(16 * 1024 * 1024).Get(); err != nil {
			return mapErr(err)
		}

		for _, f := range resp.Data {
			if !yield(f) {
				return nil
			}
		}

		if !resp.HasMore || len(resp.Data) == 0 {
			return nil
		}

		after = resp.Data[len(resp.Data)-1].ID
	}
}

// GetFile returns a file from GET /files/{id}. A file, which does not exist (anymore), is reported as
// [os.ErrNotExist].
func (c *Client) GetFile(id string) (apiFile, error) {
	if err := c.ready(); err != nil {
		return apiFile{}, err
	}

	var resp apiFile
	err := c.newReq().
		URL("files/" + url.PathEscape(id)).
		Assert2xx(true).
		ToJSON(&resp).
		ToLimit(1024 * 1024).
		Get()

	return resp, mapNotFound(err, id)
}

// DeleteFile removes a file with DELETE /files/{id}. A file, which does not exist (anymore), is reported as
// [os.ErrNotExist].
func (c *Client) DeleteFile(id string) error {
	if err := c.ready(); err != nil {
		return err
	}

	err := c.newReq().
		URL("files/" + url.PathEscape(id)).
		Assert2xx(true).
		Delete()

	return mapNotFound(err, id)
}

// DownloadFile streams the content of a file from GET /files/{id}/content. OpenAI refuses the download of the files
// of some purposes, which is reported as [file.ErrNotDownloadable]. The caller must close the reader.
func (c *Client) DownloadFile(id string) (io.ReadCloser, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}

	var out io.ReadCloser
	err := c.newReq().
		URL("files/" + url.PathEscape(id) + "/content").
		Assert2xx(true).
		ToCloser(func(rc io.ReadCloser) { out = rc }).
		Get()
	if err != nil {
		var statusErr xhttp.UnexpectedStatusCodeError
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusBadRequest && notDownloadableRe.Match(statusErr.Body) {
			return nil, file.ErrNotDownloadable
		}

		return nil, mapNotFound(err, id)
	}

	return out, nil
}

// notDownloadableRe matches the refusal of a download, e.g. "Not allowed to download files of purpose: user_data".
var notDownloadableRe = regexp.MustCompile(`(?i)not allowed to download|not downloadable`)

// mapNotFound maps a 404 to [os.ErrNotExist] and anything else with [mapErr].
func mapNotFound(err error, id string) error {
	var statusErr xhttp.UnexpectedStatusCodeError
	if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusNotFound {
		return fmt.Errorf("file %s: %w", id, os.ErrNotExist)
	}

	return mapErr(err)
}

// ----- errors -----

// APIError is an error response of the API, e.g. {"error":{"message":"...","type":"...","param":"...","code":"..."}}.
// It is returned for every status which has no dedicated mapping (see [mapErr]) and unwraps to the underlying
// [xhttp.UnexpectedStatusCodeError], if any.
type APIError struct {
	StatusCode int
	Message    string
	Type       string
	// Param names the field of the request, which the API refused, e.g. "temperature" or "reasoning.effort".
	Param string
	Code  string
	cause error
}

func (e *APIError) Error() string {
	var sb strings.Builder
	sb.WriteString("openai api error")
	if e.StatusCode != 0 {
		sb.WriteString(" (status " + strconv.Itoa(e.StatusCode))
		if e.Code != "" {
			sb.WriteString(", " + e.Code)
		} else if e.Type != "" {
			sb.WriteString(", " + e.Type)
		}
		sb.WriteString(")")
	}
	if e.Message != "" {
		sb.WriteString(": " + e.Message)
	}
	return sb.String()
}

func (e *APIError) Unwrap() error {
	return e.cause
}

// apiError is the wire representation of an error object.
type apiError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Param   string `json:"param"`
	Code    string `json:"code"`
}

func (e *apiError) UnmarshalJSON(data []byte) error {
	// code and param are strings at OpenAI, but other servers send numbers or null
	var w struct {
		Message string          `json:"message"`
		Type    string          `json:"type"`
		Param   json.RawMessage `json:"param"`
		Code    json.RawMessage `json:"code"`
	}
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}

	*e = apiError{Message: w.Message, Type: w.Type, Param: rawString(w.Param), Code: rawString(w.Code)}
	return nil
}

// rawString returns a json string or another json value as text, and nothing for null.
func rawString(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}

	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}

	return s
}

// asError returns the error of a failed response or of an error event of a stream, which reports a rate limit or a
// context overflow like a status would.
func (e *apiError) asError(status int) error {
	if cwe, ok := e.contextWindowError(); ok {
		return cwe
	}

	if e.Code == "rate_limit_exceeded" || e.Code == "slow_down" {
		return fmt.Errorf("%w: %s", completion.TooManyRequests, e.Message)
	}

	return &APIError{StatusCode: status, Message: e.Message, Type: e.Type, Param: e.Param, Code: e.Code}
}

// billingCodes are the codes and types of a 429, which reports an exhausted quota or budget instead of a rate limit:
// waiting does not help.
var billingCodes = []string{"insufficient_quota", "credit_balance_exhausted", "organization_spend_limit_exceeded", "project_spend_limit_exceeded", "organization_usage_limit_exceeded"}

func (e *apiError) billing() bool {
	return slices.Contains(billingCodes, e.Code) || slices.Contains(billingCodes, e.Type)
}

var (
	// maxContextRe matches the limit in an overflow message, e.g. "This model's maximum context length is 8192
	// tokens" or "the context window of 400000 tokens".
	maxContextRe = regexp.MustCompile(`(?i)(?:maximum context length is|context window of) (\d+) tokens`)
	// requestedTokensRe matches the size of the rejected request, e.g. "However, you requested 9000 tokens" or
	// "your messages resulted in 9000 tokens".
	requestedTokensRe = regexp.MustCompile(`(?i)(?:requested|resulted in|requested about) (\d+) tokens`)
	// contextMarkerRe recognizes a context window overflow in the message.
	contextMarkerRe = regexp.MustCompile(`(?i)context[_ ]length[_ ]exceeded|maximum context length|exceeds? the (?:available )?context|context (?:size|window|length) (?:has been |was )?exceeded`)
)

// contextWindowError detects a context window overflow and extracts the reported numbers when present.
func (e *apiError) contextWindowError() (completion.ContextWindowError, bool) {
	if e.Code != "context_length_exceeded" && !contextMarkerRe.MatchString(e.Message+" "+e.Code) {
		return completion.ContextWindowError{}, false
	}

	var cwe completion.ContextWindowError
	if m := maxContextRe.FindStringSubmatch(e.Message); m != nil {
		cwe.Limit, _ = strconv.Atoi(m[1])
	}
	if m := requestedTokensRe.FindStringSubmatch(e.Message); m != nil {
		cwe.Tokens, _ = strconv.Atoi(m[1])
	}

	return cwe, true
}

// mapErr translates transport errors into the provider's defined error set: a rate limit (HTTP 429) becomes
// [completion.TooManyRequests], a context overflow a [completion.ContextWindowError] and every other status an
// [APIError] carrying the message of the response body. An exhausted quota or budget is a 429 as well, but waiting
// does not help, thus it stays an [APIError].
func mapErr(err error) error {
	if err == nil {
		return nil
	}

	var statusErr xhttp.UnexpectedStatusCodeError
	if !errors.As(err, &statusErr) {
		return err
	}

	e := parseErrorBody(statusErr.Body)

	if statusErr.StatusCode == http.StatusTooManyRequests && !e.billing() {
		if e.Message != "" {
			return fmt.Errorf("%w: %s", completion.TooManyRequests, e.Message)
		}
		return completion.TooManyRequests
	}

	if statusErr.StatusCode >= 400 && statusErr.StatusCode < 500 {
		if cwe, ok := e.contextWindowError(); ok {
			return cwe
		}
	}

	return &APIError{
		StatusCode: statusErr.StatusCode,
		Message:    e.Message,
		Type:       e.Type,
		Param:      e.Param,
		Code:       e.Code,
		cause:      statusErr,
	}
}

// parseErrorBody extracts the error object of a response body, or falls back to the raw body as message.
func parseErrorBody(body []byte) apiError {
	var w struct {
		Error *apiError `json:"error"`
	}

	if json.Unmarshal(body, &w) == nil && w.Error != nil && w.Error.Message != "" {
		return *w.Error
	}

	return apiError{Message: truncate(string(bytes.TrimSpace(body)), 1024)}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
