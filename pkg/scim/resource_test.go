// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestParseResource(t *testing.T) {
	r, err := ParseResource([]byte(`{"userName":"a","loginCount":12345678901234567890,"nested":{"x":[1,2.5]}}`))
	if err != nil {
		t.Fatal(err)
	}

	if v := r["loginCount"]; v != json.Number("12345678901234567890") {
		t.Errorf("number not kept as sent: %#v", v)
	}

	if _, ok := r["nested"].(map[string]any); !ok {
		t.Errorf("nested object has type %T", r["nested"])
	}

	for _, data := range []string{``, `[]`, `"x"`, `null`, `{"a":1`, `{"a":1} {}`, `{"a":1}x`} {
		_, err := ParseResource([]byte(data))
		var e *Error
		if !errors.As(err, &e) || e.Status != 400 || e.ScimType != ScimTypeInvalidSyntax {
			t.Errorf("%q: expected 400 invalidSyntax, got %v", data, err)
		}
	}
}

func TestResourceGet(t *testing.T) {
	r := mustResource(t, filterUser)
	r["nickName"] = nil
	tests := []struct {
		path string
		want string // the JSON of the expected value or empty if absent
	}{
		{"userName", `"Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`},
		{"USERNAME", `"Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`},
		{"name.givenName", `"givenName"`},
		{"Name.GivenName", `"givenName"`},
		{"name", `{"familyName":"familyName","givenName":"givenName"}`},
		{"loginCount", `42`},
		{"active", `true`},
		{"title", `""`},
		{"nickName", ``},
		{"missing", ``},
		{"name.missing", ``},
		{"userName.x", ``},
		{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department", `"Sales"`},
		{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager", `{"value":"00aa00aa-bb11-cc22-dd33-44ee44ee44ee"}`},
		{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager.value", `"00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`},
		{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:costCenter", ``},
		{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User", `{"department":"Sales","employeeNumber":"701984","manager":{"value":"00aa00aa-bb11-cc22-dd33-44ee44ee44ee"}}`},
		{"urn:ietf:params:scim:schemas:core:2.0:User:userName", `"Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`},
		{"urn:ietf:params:scim:schemas:core:2.0:User:name.familyName", `"familyName"`},
		{`emails[type eq "work"].value`, `"Test_User_11bb11bb-cc22-dd33-ee44-55ff55ff55ff@testuser.com"`},
		{`emails[type eq "WORK"].Value`, `"Test_User_11bb11bb-cc22-dd33-ee44-55ff55ff55ff@testuser.com"`},
		{`emails[type eq "home"]`, `{"type":"home","value":"private@home.de"}`},
		{`emails[type eq "fax"].value`, ``},
		{`emails[primary eq true].value`, `"Test_User_11bb11bb-cc22-dd33-ee44-55ff55ff55ff@testuser.com"`},
		{`emails.value`, `["Test_User_11bb11bb-cc22-dd33-ee44-55ff55ff55ff@testuser.com","private@home.de"]`},
		{`emails.display`, ``},
		{`emails[type eq`, ``},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			v, ok := r.Get(tt.path)
			if tt.want == "" {
				if ok {
					t.Fatalf("expected absent, got %#v", v)
				}

				return
			}

			if !ok {
				t.Fatalf("expected %s, got absent", tt.want)
			}

			if got := canonicalJSON(t, v); got != canonicalJSON(t, json.RawMessage(tt.want)) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestResourceString(t *testing.T) {
	r := mustResource(t, filterUser)
	tests := []struct {
		path string
		want string
	}{
		{"userName", "Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee"},
		{"loginCount", "42"},
		{"active", "true"},
		{"name", ""},
		{"emails", ""},
		{"missing", ""},
		{`emails[type eq "home"].value`, "private@home.de"},
		{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:employeeNumber", "701984"},
	}

	for _, tt := range tests {
		if got := r.String(tt.path); got != tt.want {
			t.Errorf("String(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestResourceClone(t *testing.T) {
	r := mustResource(t, filterUser)
	c := r.Clone()
	if canonicalJSON(t, r) != canonicalJSON(t, c) {
		t.Fatal("clone differs")
	}

	c["userName"] = "changed"
	c["name"].(map[string]any)["givenName"] = "changed"
	c["emails"].([]any)[0].(map[string]any)["value"] = "changed"
	c["urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"].(map[string]any)["manager"].(map[string]any)["value"] = "changed"

	if canonicalJSON(t, r) != canonicalJSON(t, mustResource(t, filterUser)) {
		t.Errorf("modifying the clone modified the original")
	}

	if Resource(nil).Clone() != nil {
		t.Errorf("clone of nil is not nil")
	}
}

func TestBool(t *testing.T) {
	tests := []struct {
		v      any
		want   bool
		wantOk bool
	}{
		{true, true, true},
		{false, false, true},
		{"True", true, true},
		{"False", false, true},
		{"true", true, true},
		{"false", false, true},
		{"TRUE", true, true},
		{" false ", false, true},
		{"yes", false, false},
		{"", false, false},
		{json.Number("1"), false, false},
		{nil, false, false},
	}

	for _, tt := range tests {
		got, ok := Bool(tt.v)
		if got != tt.want || ok != tt.wantOk {
			t.Errorf("Bool(%#v) = %v, %v, want %v, %v", tt.v, got, ok, tt.want, tt.wantOk)
		}
	}
}

func TestReferenceValue(t *testing.T) {
	tests := []struct {
		json   string
		want   string
		wantOk bool
	}{
		{`"m1"`, "m1", true},
		{`{"value":"m1","displayName":"Boss"}`, "m1", true},
		{`{"Value":"m1"}`, "m1", true},
		{`[{"$ref":"https://x/Users/m1","value":"m1"}]`, "m1", true},
		{`[{"value":null},{"value":"m2"}]`, "m2", true},
		{`[]`, "", false},
		{`{}`, "", false},
		{`""`, "", false},
		{`null`, "", false},
	}

	for _, tt := range tests {
		v, err := decodeJSON([]byte(tt.json))
		if err != nil {
			t.Fatal(err)
		}

		got, ok := ReferenceValue(v)
		if got != tt.want || ok != tt.wantOk {
			t.Errorf("ReferenceValue(%s) = %q, %v, want %q, %v", tt.json, got, ok, tt.want, tt.wantOk)
		}
	}
}
