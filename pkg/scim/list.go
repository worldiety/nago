// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

// ListResponse is the response of a query (RFC 7644 §3.4.2), see [ListResponse.MarshalJSON].
type ListResponse struct {
	// TotalResults is the total number of matching resources, independent of the pagination.
	TotalResults int
	// StartIndex is the 1-based index of the first returned resource. Values below 1 are written as 1.
	StartIndex int
	// ItemsPerPage is the number of returned resources.
	ItemsPerPage int
	// Resources are the returned resources of this page.
	Resources []Resource
}

// MarshalJSON returns the list response message with the attributes schemas ([SchemaListResponse]),
// totalResults, startIndex, itemsPerPage and Resources, which is always an array and [] if empty.
func (l ListResponse) MarshalJSON() ([]byte, error) {
	resources := l.Resources
	if resources == nil {
		resources = []Resource{}
	}

	return json.Marshal(struct {
		Schemas      []string   `json:"schemas"`
		TotalResults int        `json:"totalResults"`
		StartIndex   int        `json:"startIndex"`
		ItemsPerPage int        `json:"itemsPerPage"`
		Resources    []Resource `json:"Resources"`
	}{
		Schemas:      []string{SchemaListResponse},
		TotalResults: l.TotalResults,
		StartIndex:   max(l.StartIndex, 1),
		ItemsPerPage: l.ItemsPerPage,
		Resources:    resources,
	})
}

// Query holds the query parameters of a GET request on a resource endpoint (RFC 7644 §3.4.2), see [ParseQuery].
type Query struct {
	// Filter is the parsed filter parameter or nil, if absent.
	Filter Filter
	// StartIndex is the 1-based index of the first returned resource.
	StartIndex int
	// Count is the maximum number of returned resources, between 0 and [MaxResults].
	Count int
	// Attributes are the names of the attributes to return, see [Project].
	Attributes []string
	// ExcludedAttributes are the names of the attributes not to return, see [Project].
	ExcludedAttributes []string
}

// ParseQuery parses the query parameters filter, startIndex, count, attributes and excludedAttributes. The
// parameter names are matched case-insensitively. A missing startIndex defaults to 1 and values below 1 are
// interpreted as 1. A missing count defaults to [MaxResults], negative values are interpreted as 0 and larger
// values as [MaxResults]. Sorting is not supported and its parameters are ignored. The returned error is an [Error]
// with status 400 and scimType invalidFilter or invalidValue.
func ParseQuery(values url.Values) (Query, error) {
	q := Query{StartIndex: 1, Count: MaxResults}
	if s := strings.TrimSpace(queryParam(values, "filter")); s != "" {
		f, err := ParseFilter(s)
		if err != nil {
			return Query{}, err
		}

		q.Filter = f
	}

	if s := strings.TrimSpace(queryParam(values, "startIndex")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return Query{}, badRequest(ScimTypeInvalidValue, "startIndex must be an integer")
		}

		q.StartIndex = max(n, 1)
	}

	if s := strings.TrimSpace(queryParam(values, "count")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return Query{}, badRequest(ScimTypeInvalidValue, "count must be an integer")
		}

		q.Count = min(max(n, 0), MaxResults)
	}

	q.Attributes = splitAttributes(queryParam(values, "attributes"))
	q.ExcludedAttributes = splitAttributes(queryParam(values, "excludedAttributes"))
	return q, nil
}

// List filters the given resources, cuts out the requested page and projects each resource of the page (see
// [Project]). The given resources are not modified.
func (q Query) List(all []Resource) ListResponse {
	var matched []Resource
	for _, r := range all {
		if q.Filter == nil || q.Filter.Match(r) {
			matched = append(matched, r)
		}
	}

	start := max(q.StartIndex, 1)
	count := min(max(q.Count, 0), MaxResults)
	page := []Resource{}
	if start-1 < len(matched) {
		page = matched[start-1 : min(start-1+count, len(matched))]
	}

	items := make([]Resource, len(page))
	for i, r := range page {
		items[i] = Project(r, q.Attributes, q.ExcludedAttributes)
	}

	return ListResponse{
		TotalResults: len(matched),
		StartIndex:   start,
		ItemsPerPage: len(items),
		Resources:    items,
	}
}

// queryParam returns the first value of the parameter, whose name matches case-insensitively.
func queryParam(values url.Values, name string) string {
	if v, ok := values[name]; ok && len(v) > 0 {
		return v[0]
	}

	for k, v := range values {
		if strings.EqualFold(k, name) && len(v) > 0 {
			return v[0]
		}
	}

	return ""
}

// splitAttributes splits a comma separated list of attribute names.
func splitAttributes(s string) []string {
	var out []string
	for _, a := range strings.Split(s, ",") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}

	return out
}
