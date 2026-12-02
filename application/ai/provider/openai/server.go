// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"go.wdy.de/nago/application/ai/completion"
)

// searchKind returns the server tool, which an action of the web search corresponds to: opening a page or searching
// in it is a [completion.WebFetch], anything else a [completion.WebSearch].
func searchKind(a *apiSearchAction) completion.ServerToolKind {
	if a != nil && (a.Type == "open_page" || a.Type == "find_in_page") {
		return completion.WebFetch
	}

	return completion.WebSearch
}

// serverCall and serverResult are the server blocks in the format of the Anthropic Messages API, see
// [completion.ServerBlock].
type serverCall struct {
	Type  string      `json:"type"`
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Input serverInput `json:"input"`
}

type serverInput struct {
	Query string `json:"query,omitempty"`
	URL   string `json:"url,omitempty"`
}

type serverResult struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   any    `json:"content"`
}

type serverError struct {
	Type      string `json:"type"`
	ErrorCode string `json:"error_code"`
}

type serverSearchHit struct {
	Type  string `json:"type"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

type serverFetchResult struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// fromAPISearchCall translates a web search call into a call and its result in the format of the Anthropic
// Messages API, which nago shows and summarizes, see [completion.ServerBlock]. A search keeps its query and the
// pages it found, opening a page or searching in it the page. The caller marks the blocks with the provider, see
// [completion.WithProvider], because only it can make sense of them.
func fromAPISearchCall(item apiOutputItem) []completion.Content {
	kind := searchKind(item.Action)
	call := serverCall{Type: "server_tool_use", ID: item.ID, Name: string(kind)}
	res := serverResult{ToolUseID: item.ID}

	var a apiSearchAction
	if item.Action != nil {
		a = *item.Action
	}

	switch kind {
	case completion.WebFetch:
		call.Input.URL = a.URL
		res.Type = "web_fetch_tool_result"
		res.Content = serverFetchResult{Type: "web_fetch_result", URL: a.URL}
	default:
		call.Input.Query = strings.Join(a.Queries, "; ")
		if call.Input.Query == "" {
			call.Input.Query = a.Query
		}
		res.Type = "web_search_tool_result"
		hits := []serverSearchHit{}
		for _, s := range a.Sources {
			if s.URL != "" && !slices.ContainsFunc(hits, func(h serverSearchHit) bool { return h.URL == s.URL }) {
				hits = append(hits, serverSearchHit{Type: "web_search_result", URL: s.URL})
			}
		}
		res.Content = hits
	}

	if item.Status == "failed" {
		res.Content = serverError{Type: res.Type + "_error", ErrorCode: "unavailable"}
	}

	callRaw, err1 := json.Marshal(call)
	resRaw, err2 := json.Marshal(res)
	if err1 != nil || err2 != nil {
		return nil
	}

	return []completion.Content{completion.ServerBlock{Raw: callRaw}, completion.ServerBlock{Raw: resRaw}}
}

// citation is a url_citation of a text, without its position, which is relative to the text before the split, see
// citedTexts. Its url and title are what [completion.Text.Sources] reads.
type citation struct {
	Type  string `json:"type"`
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// citedTexts splits the text of an answer at its citations, like the Messages API of Anthropic does, so that nago
// shows the sources of a part right behind it. The model cites inline, e.g. "([example.com](https://…))", and a
// url_citation marks such a span. Every part keeps the text, which the model wrote, including the span, because the
// model reads its former answer as it was, and shows the user the text before the span, see
// [completion.Text.Display], followed by the links of its citations. A text, whose citations do not match their
// spans, is kept as it is, with its inline citations and without the citations.
func citedTexts(text string, anns []apiAnnotation) []completion.Text {
	var cites []apiAnnotation
	for _, a := range anns {
		if a.Type == "url_citation" && a.URL != "" {
			cites = append(cites, a)
		}
	}

	if len(cites) == 0 {
		return []completion.Text{{Text: text}}
	}

	spans, ok := citationSpans(text, cites)
	if !ok {
		return []completion.Text{{Text: text}}
	}

	var res []completion.Text
	pos := 0
	for _, sp := range spans {
		raw, err := json.Marshal(sp.cites)
		if err != nil {
			return []completion.Text{{Text: text}}
		}

		part := completion.Text{Text: text[pos:sp.end], Display: strings.TrimRight(text[pos:sp.start], " \t"), Citations: raw}
		if strings.TrimSpace(part.Display) == "" && len(res) > 0 {
			// a citation right behind another one belongs to the same part
			prev := &res[len(res)-1]
			var merged []citation
			_ = json.Unmarshal(prev.Citations, &merged)
			merged = append(merged, sp.cites...)
			prev.Text += part.Text
			prev.Citations, _ = json.Marshal(merged)
		} else {
			res = append(res, part)
		}

		pos = sp.end
	}

	if pos < len(text) {
		res = append(res, completion.Text{Text: text[pos:]})
	}

	return res
}

// span is the byte range of an inline citation in a text, with the citations which mark it.
type span struct {
	start, end int
	cites      []citation
}

// citationSpans returns the spans of the citations as byte offsets, ordered and without overlaps. The API counts
// the positions in characters, which is tried first; as the unit is not documented, UTF-16 code units and bytes are
// tried as well. The unit fits, if every span is a valid range, which names the host of its url.
func citationSpans(text string, cites []apiAnnotation) ([]span, bool) {
	for _, offsets := range [][]int{runeOffsets(text), utf16Offsets(text), nil} {
		spans, ok := spansIn(text, cites, offsets)
		if ok {
			return spans, true
		}
	}

	return nil, false
}

// spansIn returns the spans, whose positions are converted to byte offsets by offsets, which is indexed by the
// position; nil offsets are byte positions already.
func spansIn(text string, cites []apiAnnotation, offsets []int) ([]span, bool) {
	toByte := func(i int) (int, bool) {
		if offsets == nil {
			return i, i >= 0 && i <= len(text) && (i == len(text) || utf8.RuneStart(text[i]))
		}
		if i < 0 || i >= len(offsets) {
			return 0, false
		}
		return offsets[i], offsets[i] >= 0
	}

	var spans []span
	for _, c := range cites {
		start, ok1 := toByte(c.StartIndex)
		end, ok2 := toByte(c.EndIndex)
		if !ok1 || !ok2 || start >= end || !namesHost(text[start:end], c.URL) {
			return nil, false
		}

		cite := citation{Type: c.Type, URL: c.URL, Title: c.Title}
		if i := slices.IndexFunc(spans, func(s span) bool { return s.start == start && s.end == end }); i >= 0 {
			spans[i].cites = append(spans[i].cites, cite)
			continue
		}

		spans = append(spans, span{start: start, end: end, cites: []citation{cite}})
	}

	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
	for i := 1; i < len(spans); i++ {
		if spans[i].start < spans[i-1].end {
			return nil, false
		}
	}

	return spans, true
}

// namesHost reports whether the span of a citation names the host of its url, e.g. "([example.com](…))".
func namesHost(s, rawURL string) bool {
	if strings.Contains(s, rawURL) {
		return true
	}

	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return false
	}

	return strings.Contains(strings.ToLower(s), strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."))
}

// runeOffsets returns the byte offset of every character position of the text, including the end.
func runeOffsets(text string) []int {
	offsets := make([]int, 0, len(text)+1)
	for i := range text {
		offsets = append(offsets, i)
	}

	return append(offsets, len(text))
}

// utf16Offsets returns the byte offset of every UTF-16 position of the text, including the end. The second unit
// of a surrogate pair has no valid offset and gets -1.
func utf16Offsets(text string) []int {
	offsets := make([]int, 0, len(text)+1)
	for i, r := range text {
		offsets = append(offsets, i)
		if utf16.RuneLen(r) == 2 {
			offsets = append(offsets, -1)
		}
	}

	return append(offsets, len(text))
}
