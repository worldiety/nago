// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ssr

import (
	"strings"
	"testing"

	"go.wdy.de/nago/presentation/proto"
)

func TestRenderFileDropArea(t *testing.T) {
	var sb strings.Builder
	for _, area := range []*proto.FileDropArea{
		{Content: &proto.TextView{Value: "files"}, Frame: proto.Frame{Width: "10rem"}, Label: "drop it", ScopeID: "secret"},
		{},
	} {
		if err := RenderComponent(area).Render(&sb); err != nil {
			t.Fatal(err)
		}
	}

	html := sb.String()
	for _, want := range []string{"files", "10rem"} {
		if !strings.Contains(html, want) {
			t.Errorf("%q is missing in %s", want, html)
		}
	}

	// nobody can drop anything onto a static page
	for _, unexpected := range []string{"drop it", "secret", "data-ssr-unknown"} {
		if strings.Contains(html, unexpected) {
			t.Errorf("%q is unexpected in %s", unexpected, html)
		}
	}
}
