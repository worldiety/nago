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
	"net/http/httptest"
	"testing"
)

func TestErrorMarshalJSON(t *testing.T) {
	tests := []struct {
		err  *Error
		want string
	}{
		{
			err:  NewError(404, "", "Resource 23B51B0E5D7AE9110A49411D@7cca31655d49f3640a494224 not found"),
			want: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:Error"],"status":"404","detail":"Resource 23B51B0E5D7AE9110A49411D@7cca31655d49f3640a494224 not found"}`,
		},
		{
			err:  NewError(409, ScimTypeUniqueness, "userName exists"),
			want: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:Error"],"status":"409","scimType":"uniqueness","detail":"userName exists"}`,
		},
		{
			err:  NewError(400, ScimTypeInvalidPath, ""),
			want: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:Error"],"status":"400","scimType":"invalidPath"}`,
		},
	}

	for _, tt := range tests {
		if got := canonicalJSON(t, tt.err); got != tt.want {
			t.Errorf("got  %s\nwant %s", got, tt.want)
		}
	}
}

func TestErrorError(t *testing.T) {
	if got := NewError(400, ScimTypeInvalidFilter, "bad").Error(); got != "scim: 400 invalidFilter: bad" {
		t.Errorf("unexpected message %q", got)
	}

	if got := NewError(404, "", "").Error(); got != "scim: 404" {
		t.Errorf("unexpected message %q", got)
	}
}

func TestAsError(t *testing.T) {
	e := NewError(409, ScimTypeUniqueness, "dup")
	if got := AsError(fmt.Errorf("wrapped: %w", e)); got != e {
		t.Errorf("expected the wrapped error, got %v", got)
	}

	if got := AsError(errors.New("secret database failure")); got.Status != 500 || got.Detail != "internal server error" {
		t.Errorf("unexpected error %v", got)
	}

	if AsError(nil) != nil {
		t.Errorf("expected nil")
	}
}

func TestWriteError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, NewError(404, "", "not found"))
	if rec.Code != 404 {
		t.Errorf("unexpected status %d", rec.Code)
	}

	if ct := rec.Header().Get("Content-Type"); ct != ContentType {
		t.Errorf("unexpected content type %q", ct)
	}

	if got, want := rec.Body.String(), `{"schemas":["urn:ietf:params:scim:api:messages:2.0:Error"],"status":"404","detail":"not found"}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
