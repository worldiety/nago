// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"maps"
	"slices"
	"sync/atomic"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

// pressedButtons returns the label of each button, which tells assistive technologies, whether it is pressed, with
// "true" or "false".
func pressedButtons(w *nagotest.Window) map[string]string {
	res := map[string]string{}
	all := w.FindAll(nagotest.Type[*proto.Accessible]())
	for i, n := range all.Nodes() {
		if a := n.Component.(*proto.Accessible); a.Pressed != "" {
			res[all.At(i).Text()] = string(a.Pressed)
		}
	}
	return res
}

// segmentGroup returns the group of the buttons.
func segmentGroup(w *nagotest.Window) *proto.Accessible {
	return w.Find(nagotest.Where("group", func(n nagotest.Node) bool {
		a, ok := n.Component.(*proto.Accessible)
		return ok && a.Role == "group"
	})).Node().Component.(*proto.Accessible)
}

// openSegments opens a window with a segmented control of the given options, whose state starts with initial, and
// a text with its value. Each call of an observer of the state counts.
func openSegments(t *testing.T, initial string, configure func(c ui.TSegmentedControl) ui.TSegmentedControl, calls *atomic.Int32) *nagotest.Window {
	t.Helper()
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.nago.ui.segmented")
		cfg.RootView("page", func(wnd core.Window) core.View {
			state := core.StateOf[string](wnd, "period").Init(func() string { return initial })
			state.Observe(func(string) { calls.Add(1) })
			c := ui.SegmentedControl("Zeitraum", state,
				ui.SegmentedOption{Value: "day", Label: "Tag"},
				ui.SegmentedOption{Value: "week", Label: "Woche"},
			)
			return ui.VStack(configure(c), ui.Text("value="+state.Get()))
		})
	})
	return app.Open(t, nil, "page")
}

// TestSegmentedControl clicks through the segments: exactly the chosen button is pressed, a click on another one sets
// the state and calls its observers once, a click on the chosen one changes nothing.
func TestSegmentedControl(t *testing.T) {
	var calls atomic.Int32
	w := openSegments(t, "day", func(c ui.TSegmentedControl) ui.TSegmentedControl {
		return c.Append(ui.SegmentedOption{Value: "month", Label: "Monat"})
	}, &calls)

	want := map[string]string{"Tag": "true", "Woche": "false", "Monat": "false"}
	if got := pressedButtons(w); !maps.Equal(got, want) {
		t.Fatalf("pressed %v, want %v", got, want)
	}

	if g := segmentGroup(w); g.Label != "Zeitraum" {
		t.Errorf("the group is named %q, want Zeitraum", g.Label)
	}

	w.Click(w.Find(nagotest.Text("Monat")))
	w.Find(nagotest.Text("value=month"))
	if n := calls.Load(); n != 1 {
		t.Errorf("observers called %d times, want 1", n)
	}
	want = map[string]string{"Tag": "false", "Woche": "false", "Monat": "true"}
	if got := pressedButtons(w); !maps.Equal(got, want) {
		t.Errorf("pressed %v, want %v", got, want)
	}

	w.Click(w.Find(nagotest.Text("Monat")))
	w.Find(nagotest.Text("value=month"))
	if n := calls.Load(); n != 1 {
		t.Errorf("a click on the chosen button called the observers, %d calls", n)
	}

	w.Click(w.Find(nagotest.Text("Tag")))
	w.Find(nagotest.Text("value=day"))
	if n := calls.Load(); n != 2 {
		t.Errorf("observers called %d times, want 2", n)
	}
}

// TestSegmentedControlUnknownValue shows no button as pressed, if the state holds no value of an option, and a click
// still chooses one.
func TestSegmentedControlUnknownValue(t *testing.T) {
	var calls atomic.Int32
	w := openSegments(t, "", func(c ui.TSegmentedControl) ui.TSegmentedControl { return c }, &calls)

	want := map[string]string{"Tag": "false", "Woche": "false"}
	if got := pressedButtons(w); !maps.Equal(got, want) {
		t.Fatalf("pressed %v, want %v", got, want)
	}

	w.Click(w.Find(nagotest.Text("Woche")))
	w.Find(nagotest.Text("value=week"))
}

// TestSegmentedControlDisabled disables all buttons of the control or a single one by its option.
func TestSegmentedControlDisabled(t *testing.T) {
	var calls atomic.Int32
	w := openSegments(t, "day", func(c ui.TSegmentedControl) ui.TSegmentedControl {
		return c.Append(ui.SegmentedOption{Value: "month", Label: "Monat", Disabled: true}).SupportingText("Wie weit")
	}, &calls)

	w.Find(nagotest.Text("Woche")).Enabled()
	if d := w.Find(nagotest.And(nagotest.Type[*proto.Stack](), nagotest.Containing(nagotest.Text("Monat")), nagotest.Label("Monat"))).Node().Component.(*proto.Stack).Disabled; !d {
		t.Error("the disabled option is enabled")
	}
	if g := segmentGroup(w); g.Description != "Wie weit" {
		t.Errorf("the group is described by %q, want the supporting text", g.Description)
	}
	w.Find(nagotest.Text("Wie weit"))

	w = openSegments(t, "day", func(c ui.TSegmentedControl) ui.TSegmentedControl { return c.Disabled(true) }, &calls)
	for _, label := range []string{"Tag", "Woche"} {
		if d := w.Find(nagotest.And(nagotest.Type[*proto.Stack](), nagotest.Label(label))).Node().Component.(*proto.Stack).Disabled; !d {
			t.Errorf("%s is enabled", label)
		}
	}
}

// TestSegmentedControlWithoutState shows the buttons disabled without a state.
func TestSegmentedControlWithoutState(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.nago.ui.segmented.nostate")
		cfg.RootView("page", func(wnd core.Window) core.View {
			return ui.SegmentedControl("", nil, ui.SegmentedOption{Value: "a", Label: "A"})
		})
	})
	w := app.Open(t, nil, "page")
	if d := w.Find(nagotest.And(nagotest.Type[*proto.Stack](), nagotest.Label("A"))).Node().Component.(*proto.Stack).Disabled; !d {
		t.Error("a button without a state is enabled")
	}
}

// TestSegmentedControlAppend appends to one control twice: neither value sees the options of the other one, and the
// slice of the caller stays as it is.
func TestSegmentedControlAppend(t *testing.T) {
	opts := make([]ui.SegmentedOption, 1, 4)
	opts[0] = ui.SegmentedOption{Value: "a", Label: "A"}
	base := ui.SegmentedControl("", nil, opts...)
	ab := base.Append(ui.SegmentedOption{Value: "b", Label: "B"})
	ac := base.Append(ui.SegmentedOption{Value: "c", Label: "C"})
	abd := ab.Append(ui.SegmentedOption{Value: "d", Label: "D"})

	labels := func(c ui.TSegmentedControl) []string {
		var res []string
		app := nagotest.New(t, func(cfg *application.Configurator) {
			cfg.SetApplicationID("de.worldiety.nago.ui.segmented.append")
			cfg.RootView("page", func(wnd core.Window) core.View { return c })
		})
		w := app.Open(t, nil, "page")
		for _, n := range w.FindAll(nagotest.Type[*proto.Stack]()).Nodes() {
			if h := n.Component.(*proto.Stack); h.AccessibilityLabel != "" {
				res = append(res, string(h.AccessibilityLabel))
			}
		}
		return res
	}

	for _, r := range []struct {
		c    ui.TSegmentedControl
		want []string
	}{
		{base, []string{"A"}},
		{ab, []string{"A", "B"}},
		{ac, []string{"A", "C"}},
		{abd, []string{"A", "B", "D"}},
	} {
		if got := labels(r.c); !slices.Equal(got, r.want) {
			t.Errorf("labels %v, want %v", got, r.want)
		}
	}
	if len(opts) != 1 || opts[:2][1].Value != "" {
		t.Errorf("the slice of the caller changed: %v", opts[:2])
	}
}
