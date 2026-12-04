// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package http

import (
	"net/http"
	"testing"
)

func TestIsolateContent(t *testing.T) {
	tests := []struct {
		mediaType   string
		contentType string
		sandbox     bool
	}{
		// an SVG or an HTML file opened as a page runs without scripts and without the origin of the application
		{mediaType: "image/svg+xml", contentType: "image/svg+xml", sandbox: true},
		{mediaType: "text/html; charset=utf-8", contentType: "text/html; charset=utf-8", sandbox: true},
		{mediaType: "image/png", contentType: "image/png", sandbox: true},
		// Chrome does not show a sandboxed PDF
		{mediaType: "application/pdf", contentType: "application/pdf", sandbox: false},
		{mediaType: "Application/PDF; charset=binary", contentType: "Application/PDF; charset=binary", sandbox: false},
		// an unknown type is left to the handler, e.g. to http.ServeContent
		{mediaType: "", contentType: "", sandbox: true},
	}

	for _, tt := range tests {
		h := http.Header{}
		IsolateContent(h, tt.mediaType)

		if got := h.Get("Content-Type"); got != tt.contentType {
			t.Errorf("%q: Content-Type = %q, want %q", tt.mediaType, got, tt.contentType)
		}

		if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%q: X-Content-Type-Options = %q, want nosniff", tt.mediaType, got)
		}

		if got := h.Get("Content-Security-Policy") == "sandbox"; got != tt.sandbox {
			t.Errorf("%q: sandbox = %v, want %v", tt.mediaType, got, tt.sandbox)
		}
	}
}
