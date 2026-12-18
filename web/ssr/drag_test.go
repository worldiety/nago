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

func TestRenderDragScope(t *testing.T) {
	text := func(s string) proto.Component { return &proto.TextView{Value: proto.Str(s)} }
	node := RenderComponent(&proto.DragScope{Content: &proto.Stack{Children: proto.Components{
		&proto.DragList{Gap: "1rem", Empty: text("nothing"), Items: proto.DragItems{
			{Id: "a", Content: &proto.Stack{Children: proto.Components{&proto.DragHandle{Item: "a"}, text("first")}}},
			{Id: "b"},
			{Id: "c", Content: text("second")},
		}},
		&proto.DragList{Empty: text("no entries")},
	}}})

	var sb strings.Builder
	if err := node.Render(&sb); err != nil {
		t.Fatal(err)
	}

	html := sb.String()
	for _, want := range []string{"first", "second", "no entries", "gap:1rem"} {
		if !strings.Contains(html, want) {
			t.Errorf("%q is missing in %s", want, html)
		}
	}
	for _, unexpected := range []string{"nothing", "data-ssr-unknown"} {
		if strings.Contains(html, unexpected) {
			t.Errorf("%q is unexpected in %s", unexpected, html)
		}
	}
}
