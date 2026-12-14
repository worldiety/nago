// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
)

// TestDialogBodyFullWidth ensures that the width of a body refers to the dialog: a single view in between without the
// full width would be as wide as its content, thus a body of the full width would shrink, e.g. a row with a spacer.
func TestDialogBodyFullWidth(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.nago.ui.dialog")
		cfg.RootView("dialog", func(wnd core.Window) core.View {
			return ui.Modal(ui.Dialog(ui.Text("body")).Title(ui.Text("title")).Frame(ui.Frame{Width: ui.L560}))
		})
		cfg.RootView("alert", func(wnd core.Window) core.View {
			presented := core.AutoState[bool](wnd).Init(func() bool { return true })
			return alert.Dialog("title", ui.Text("body"), presented, alert.Ok())
		})
	})

	for _, path := range []core.NavigationPath{"dialog", "alert"} {
		t.Run(string(path), func(t *testing.T) {
			body := app.Open(t, nil, path).Find(nagotest.Text("body")).Node()

			within, scrollViews := false, 0
			for _, parent := range body.Parents {
				var width proto.Length
				switch v := parent.(type) {
				case *proto.Stack:
					if v.HtmlTag == "dialog" {
						within = true
						continue // has the width of the dialog
					}
					width = v.Frame.Width
				case *proto.ScrollView:
					scrollViews++
					width = v.Frame.Width
				default:
					if within {
						t.Fatalf("unexpected parent %T of the body", parent)
					}
				}

				if within && width != proto.Length(ui.Full) {
					t.Errorf("%T between the dialog and its body has the width %q, want %q", parent, width, ui.Full)
				}
			}

			if !within || scrollViews == 0 {
				t.Fatalf("the body is within a dialog: %v, within %d scroll views", within, scrollViews)
			}
		})
	}
}

// TestDialogCentersNarrowBody ensures that a body, which is narrower than the dialog, stays in its center. The scroll
// view around it does not align its content, so that the body must be within a stack, which does.
func TestDialogCentersNarrowBody(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.nago.ui.dialog")
		cfg.RootView("dialog", func(wnd core.Window) core.View {
			return ui.Modal(ui.Dialog(ui.Text("body")))
		})
	})

	body := app.Open(t, nil, "dialog").Find(nagotest.Text("body")).Node()
	stack, ok := body.Parents[len(body.Parents)-1].(*proto.Stack)
	if !ok || stack.Alignment != proto.Center {
		t.Fatalf("expected the body within a centering stack, got %T", body.Parents[len(body.Parents)-1])
	}
}
