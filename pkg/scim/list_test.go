// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"errors"
	"fmt"
	"net/url"
	"testing"
)

func TestListResponseMarshalJSON(t *testing.T) {
	tests := []struct {
		name string
		list ListResponse
		want string
	}{
		{
			name: "entra: zero results",
			list: ListResponse{StartIndex: 1, ItemsPerPage: 0},
			want: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":0,"startIndex":1,"itemsPerPage":0,"Resources":[]}`,
		},
		{
			name: "start index defaults to 1",
			list: ListResponse{Resources: []Resource{}},
			want: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":0,"startIndex":1,"itemsPerPage":0,"Resources":[]}`,
		},
		{
			name: "one result",
			list: ListResponse{TotalResults: 3, StartIndex: 2, ItemsPerPage: 1, Resources: []Resource{{"id": "a", "n": 1}}},
			want: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":3,"startIndex":2,"itemsPerPage":1,"Resources":[{"id":"a","n":1}]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := canonicalJSON(t, tt.list); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestParseQuery(t *testing.T) {
	q, err := ParseQuery(url.Values{
		"excludedAttributes": {"members"},
		"filter":             {`displayName eq "displayName"`},
	})
	if err != nil {
		t.Fatal(err)
	}

	if q.Filter == nil || q.StartIndex != 1 || q.Count != MaxResults || len(q.Attributes) != 0 || fmt.Sprint(q.ExcludedAttributes) != "[members]" {
		t.Errorf("unexpected query %+v", q)
	}

	q, err = ParseQuery(url.Values{"startIndex": {"0"}, "COUNT": {"1000"}, "attributes": {"userName, name.givenName,"}})
	if err != nil {
		t.Fatal(err)
	}

	if q.Filter != nil || q.StartIndex != 1 || q.Count != MaxResults || fmt.Sprint(q.Attributes) != "[userName name.givenName]" {
		t.Errorf("unexpected query %+v", q)
	}

	q, err = ParseQuery(url.Values{"startIndex": {"5"}, "count": {"-1"}})
	if err != nil {
		t.Fatal(err)
	}

	if q.StartIndex != 5 || q.Count != 0 {
		t.Errorf("unexpected query %+v", q)
	}

	for _, values := range []url.Values{
		{"filter": {`userName eq`}},
		{"count": {"x"}},
		{"startIndex": {"1.5"}},
	} {
		_, err := ParseQuery(values)
		var e *Error
		if !errors.As(err, &e) || e.Status != 400 {
			t.Errorf("%v: expected 400, got %v", values, err)
		}
	}
}

func TestQueryList(t *testing.T) {
	var all []Resource
	for i := 1; i <= 5; i++ {
		all = append(all, Resource{"id": fmt.Sprint(i), "userName": fmt.Sprintf("user%d", i), "active": i%2 == 1, "title": "t"})
	}

	tests := []struct {
		name  string
		query url.Values
		want  string
	}{
		{
			name:  "all",
			query: url.Values{"attributes": {"id"}},
			want:  `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":5,"startIndex":1,"itemsPerPage":5,"Resources":[{"id":"1"},{"id":"2"},{"id":"3"},{"id":"4"},{"id":"5"}]}`,
		},
		{
			name:  "page",
			query: url.Values{"startIndex": {"2"}, "count": {"2"}, "excludedAttributes": {"title,active"}},
			want:  `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":5,"startIndex":2,"itemsPerPage":2,"Resources":[{"id":"2","userName":"user2"},{"id":"3","userName":"user3"}]}`,
		},
		{
			name:  "filter",
			query: url.Values{"filter": {`active eq true and userName ne "user3"`}, "attributes": {"userName"}},
			want:  `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":2,"startIndex":1,"itemsPerPage":2,"Resources":[{"id":"1","userName":"user1"},{"id":"5","userName":"user5"}]}`,
		},
		{
			name:  "count zero",
			query: url.Values{"count": {"0"}},
			want:  `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":5,"startIndex":1,"itemsPerPage":0,"Resources":[]}`,
		},
		{
			name:  "start index beyond the results",
			query: url.Values{"startIndex": {"10"}},
			want:  `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":5,"startIndex":10,"itemsPerPage":0,"Resources":[]}`,
		},
		{
			name:  "no match",
			query: url.Values{"filter": {`userName eq "non-existent user"`}},
			want:  `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":0,"startIndex":1,"itemsPerPage":0,"Resources":[]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := ParseQuery(tt.query)
			if err != nil {
				t.Fatal(err)
			}

			if got := canonicalJSON(t, q.List(all)); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}
