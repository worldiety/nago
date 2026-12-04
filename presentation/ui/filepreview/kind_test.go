// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package filepreview

import "testing"

func TestKindOf(t *testing.T) {
	tests := []struct {
		name, mimeType string
		want           Kind
	}{
		{"a.png", "image/png", KindImage},
		{"a.jpg", "image/jpeg", KindImage},
		{"a.svg", "image/svg+xml", KindImage},
		{"a.svg", "", KindImage},
		{"a.svg", "application/octet-stream", KindImage},
		// a cut SVG, which the chat shows as text
		{"a.svg", "text/plain", KindText},
		{"a.pdf", "application/pdf", KindPDF},
		{"a.pdf", "", KindPDF},
		{"a.mp4", "video/mp4", KindVideo},
		{"a.md", "text/markdown", KindMarkdown},
		{"a.md", "text/plain; charset=utf-8", KindMarkdown},
		{"a.csv", "text/csv", KindText},
		{"a.json", "application/json", KindText},
		{"a.go", "", KindText},
		{"a.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", KindNone},
		{"a.bin", "application/octet-stream", KindNone},
	}

	for _, tt := range tests {
		if got := KindOf(tt.name, tt.mimeType); got != tt.want {
			t.Errorf("KindOf(%q, %q) = %v, want %v", tt.name, tt.mimeType, got, tt.want)
		}
	}
}
