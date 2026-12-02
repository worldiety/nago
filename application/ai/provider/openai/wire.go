// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import "encoding/json"

// ----- request -----

// apiRequest is the body of POST /responses. Store is always false and must be sent, because the API stores a
// response by default.
type apiRequest struct {
	Model           string        `json:"model"`
	Input           []any         `json:"input"`
	Tools           []any         `json:"tools,omitempty"`
	ToolChoice      any           `json:"tool_choice,omitempty"`
	MaxOutputTokens int           `json:"max_output_tokens,omitempty"`
	MaxToolCalls    int           `json:"max_tool_calls,omitempty"`
	Temperature     *float64      `json:"temperature,omitempty"`
	TopP            *float64      `json:"top_p,omitempty"`
	Reasoning       *apiReasoning `json:"reasoning,omitempty"`
	Include         []string      `json:"include,omitempty"`
	Store           bool          `json:"store"`
	Stream          bool          `json:"stream,omitempty"`
}

type apiReasoning struct {
	Effort  string `json:"effort,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// apiMessageItem is a message of the input. The content of a user message is a list of parts, that of an assistant
// or developer message its text.
type apiMessageItem struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// apiInputText is an input_text part.
type apiInputText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// apiInputImage is an input_image part, referencing the image by a (data) url or a file id.
type apiInputImage struct {
	Type     string `json:"type"`
	ImageURL string `json:"image_url,omitempty"`
	FileID   string `json:"file_id,omitempty"`
	Detail   string `json:"detail"`
}

// apiInputFile is an input_file part, carrying the file inline as data url or referencing it by a file id or url.
type apiInputFile struct {
	Type     string `json:"type"`
	FileID   string `json:"file_id,omitempty"`
	FileData string `json:"file_data,omitempty"`
	FileURL  string `json:"file_url,omitempty"`
	Filename string `json:"filename,omitempty"`
}

type apiFunctionCallItem struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// apiFunctionCallOutputItem answers a function call. Output is the text of the result, or a list of parts, if the
// result carries images or files.
type apiFunctionCallOutputItem struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output any    `json:"output"`
}

// apiReasoningItem replays the reasoning of a former answer. Without storage, the encrypted content carries it.
type apiReasoningItem struct {
	Type             string           `json:"type"`
	ID               string           `json:"id,omitempty"`
	Summary          []apiSummaryText `json:"summary"`
	EncryptedContent string           `json:"encrypted_content,omitempty"`
}

type apiSummaryText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type apiFunctionTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
	Strict      bool            `json:"strict"`
}

type apiWebSearchTool struct {
	Type    string            `json:"type"`
	Filters *apiSearchFilters `json:"filters,omitempty"`
	// UserLocation is approximate without details, because the search assumes the United States otherwise.
	UserLocation apiUserLocation `json:"user_location"`
}

type apiUserLocation struct {
	Type string `json:"type"`
}

type apiSearchFilters struct {
	AllowedDomains []string `json:"allowed_domains,omitempty"`
	BlockedDomains []string `json:"blocked_domains,omitempty"`
}

type apiFunctionChoice struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// ----- response -----

type apiResponse struct {
	ID                string          `json:"id"`
	Status            string          `json:"status"`
	Model             string          `json:"model"`
	Output            []apiOutputItem `json:"output"`
	Usage             *apiUsage       `json:"usage"`
	ToolUsage         *apiToolUsage   `json:"tool_usage"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Error *apiError `json:"error"`
}

// apiOutputItem is an item of the output: a message, a function call, a reasoning or a web search call.
type apiOutputItem struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Status string `json:"status"`

	// message
	Role    string          `json:"role"`
	Content []apiOutputPart `json:"content"`

	// function_call
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`

	// reasoning
	Summary          []apiSummaryText `json:"summary"`
	EncryptedContent string           `json:"encrypted_content"`

	// web_search_call
	Action *apiSearchAction `json:"action"`
}

// apiOutputPart is a part of an output message: an output_text or a refusal.
type apiOutputPart struct {
	Type        string          `json:"type"`
	Text        string          `json:"text"`
	Refusal     string          `json:"refusal"`
	Annotations []apiAnnotation `json:"annotations"`
}

// apiAnnotation is an annotation of an output_text, e.g. a url_citation of a web search.
type apiAnnotation struct {
	Type       string `json:"type"`
	StartIndex int    `json:"start_index"`
	EndIndex   int    `json:"end_index"`
	URL        string `json:"url"`
	Title      string `json:"title"`
}

// apiSearchAction is what a web search call did: search, open_page or find_in_page.
type apiSearchAction struct {
	Type    string   `json:"type"`
	Query   string   `json:"query"`
	Queries []string `json:"queries"`
	URL     string   `json:"url"`
	Pattern string   `json:"pattern"`
	Sources []struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"sources"`
}

// apiToolUsage counts the billed calls of the built-in tools.
type apiToolUsage struct {
	WebSearch *struct {
		NumRequests int `json:"num_requests"`
	} `json:"web_search"`
}

type apiUsage struct {
	InputTokens        int `json:"input_tokens"`
	InputTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputTokens int `json:"output_tokens"`
}

// ----- models and files -----

type apiModel struct {
	ID      string `json:"id"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
	// ShutdownDate is the day, from which the model does not answer anymore, e.g. 2026-12-11. Optional.
	ShutdownDate string `json:"shutdown_date"`
}

type apiFile struct {
	ID        string `json:"id"`
	Bytes     int64  `json:"bytes"`
	CreatedAt int64  `json:"created_at"`
	FileName  string `json:"filename"`
	Purpose   string `json:"purpose"`
}
