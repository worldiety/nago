// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uisession

import (
	"maps"
	"strings"
	"testing"

	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/presentation/core"
)

func TestReturnTo(t *testing.T) {
	for _, values := range []core.Values{{}, {"nonce": "a-b_c", "name": "C++ & 100 % Büro=1?#"}, {"nonce": "a-b_c", "#": "section"}} {
		path, got, ok := parseReturnTarget(returnTarget(ReturnTo("account/tokens/authorize", values)))
		if !ok || path != "account/tokens/authorize" || !maps.Equal(got, values) {
			t.Errorf("expected %v, got %s %v %v", values, path, got, ok)
		}
	}
}

// The sign-in leads to the start page anyway, so its address stays short.
func TestReturnToStartPage(t *testing.T) {
	if got := ReturnTo(".", nil); len(got) != 0 {
		t.Errorf("expected no values, got %v", got)
	}
	if path, values, ok := parseReturnTarget(returnTarget(ReturnTo(".", core.Values{"a": "b"}))); !ok || path != "." || values["a"] != "b" {
		t.Errorf("the parameters of the start page must return, got %s %v %v", path, values, ok)
	}
}

// The login page must not send a user to another site.
func TestReturnTargetStaysInApplication(t *testing.T) {
	for _, target := range []string{
		"", "?a=b", "/", "//evil.example", "/evil", "https://evil.example", "https:evil.example", "evil.example",
		`\\evil.example`, "javascript:alert(1)", "data:text/html,x", "a/*", "a b", "a\nb", "account?%zz",
		"account/profile?a=" + strings.Repeat("a", session.MaxReturnTo),
	} {
		if path, _, ok := parseReturnTarget(target); ok {
			t.Errorf("%q must not be a target, got %q", target, path)
		}
		if got := returnTarget(core.Values{returnKey: target}); got != "" {
			t.Errorf("%q must be ignored, got %q", target, got)
		}
	}

	if path, _, ok := parseReturnTarget("account/profile"); !ok || path != "account/profile" {
		t.Errorf("counter row: a page of the application is a target, got %q %v", path, ok)
	}
}
