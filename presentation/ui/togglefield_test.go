// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"testing"

	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

// TestToggleFieldTopLeading: the toggle stays at the first line of a wrapping label, instead of being centered
// beside the whole text block, thus the stack of the field aligns its children at the top.
func TestToggleFieldTopLeading(t *testing.T) {
	s := renderStack(t, ui.ToggleField("a label, which wraps under layout pressure", false).Frame(ui.Frame{Width: ui.L64}))
	if s.Alignment != proto.TopLeading {
		t.Fatalf("alignment = %v, want %v", s.Alignment, proto.TopLeading)
	}
}
