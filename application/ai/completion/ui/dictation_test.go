// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion

import "testing"

func TestAppendDictation(t *testing.T) {
	tests := []struct{ draft, text, want string }{
		{"", " Hallo ", "Hallo"},
		{"Hallo", "Welt", "Hallo Welt"},
		{"Hallo ", "Welt", "Hallo Welt"},
		{"Hallo\n", "Welt", "Hallo\nWelt"},
		{"Grüß", "Gott", "Grüß Gott"},
	}

	for _, tt := range tests {
		if got := appendDictation(tt.draft, tt.text); got != tt.want {
			t.Errorf("%q + %q: got %q, want %q", tt.draft, tt.text, got, tt.want)
		}
	}
}
