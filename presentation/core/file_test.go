// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"strings"
	"testing"
)

func TestPathOf(t *testing.T) {
	for _, test := range []struct{ path, want string }{
		{"holiday/beach.jpg", "holiday/beach.jpg"},
		{"beach.jpg", "beach.jpg"},
		{"", "name"},
		{"/etc/passwd", "name"},
		{"a/../../b", "name"},
		{strings.Repeat("a", 5000), "name"},
	} {
		if got := PathOf(pathFile{path: test.path}); got != test.want {
			t.Errorf("%q: want %q, got %q", test.path, test.want, got)
		}
	}

	if got := PathOf(MemFile{Filename: "a.txt"}); got != "a.txt" {
		t.Errorf("unexpected path %q", got)
	}
}

type pathFile struct {
	File
	path string
}

func (f pathFile) Name() string { return "name" }
func (f pathFile) Path() string { return f.path }
