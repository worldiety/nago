// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"fmt"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

// TestAccessibilityLabelOfControl: the accessibility label of a checkbox field and of a toggle field names the
// control itself and leaves the visible label as it is. Without an accessibility label, the visible label names the
// control. No stack around the control carries the name, because a screen reader does not announce it there.
func TestAccessibilityLabelOfControl(t *testing.T) {
	fields := []struct {
		name string
		view func(label string, state *core.State[bool]) ui.DecoredView
	}{
		{"checkbox", func(label string, state *core.State[bool]) ui.DecoredView {
			return ui.CheckboxField(label, state.Get()).InputValue(state)
		}},
		{"toggle", func(label string, state *core.State[bool]) ui.DecoredView {
			return ui.ToggleField(label, state.Get()).InputValue(state)
		}},
	}

	labels := []struct{ visible, accessible, want string }{
		{visible: "", accessible: "remove position 1", want: "remove position 1"},
		{visible: "remove", accessible: "remove position 1", want: "remove position 1"},
		{visible: "remove", accessible: "", want: "remove"},
	}

	for _, field := range fields {
		for i, label := range labels {
			t.Run(fmt.Sprintf("%s/%d", field.name, i), func(t *testing.T) {
				app := nagotest.New(t, func(cfg *application.Configurator) {
					cfg.SetApplicationID("de.worldiety.ui.accessibilitylabeltest")
					cfg.RootView("field", func(wnd core.Window) core.View {
						state := core.AutoState[bool](wnd)
						return ui.VStack(
							field.view(label.visible, state).AccessibilityLabel(label.accessible),
							ui.Text(fmt.Sprintf("checked: %v", state.Get())),
						)
					})
				})

				w := app.Open(t, user.SU(), "field")

				// the name is at the control, which a user finds and changes by it
				control := w.Find(nagotest.Label(label.want))
				accessible, ok := control.Node().Component.(*proto.Accessible)
				if !ok {
					t.Fatalf("the label names %T instead of the control", control.Node().Component)
				}

				switch accessible.Content.(type) {
				case *proto.Checkbox, *proto.Toggle:
				default:
					t.Fatalf("the label names %T instead of the control", accessible.Content)
				}

				w.Type(control.Find(nagotest.Where("input", func(n nagotest.Node) bool {
					return n.Component == accessible.Content
				})), "true")
				w.Find(nagotest.Text("checked: true"))

				// the visible label stays as it is
				if label.visible != "" {
					w.Find(nagotest.Text(label.visible))
				}

				if label.accessible != "" {
					w.FindAll(nagotest.Text(label.accessible)).None()
				}
			})
		}
	}
}
