// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"sync/atomic"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

// TestDurationFieldWindow types into a duration field: the state holds H:MM, the field rewrites only complete forms,
// shows an error for a text, which is no duration, calls the observers only, when the value changes, and shows a
// state set from outside as it is.
func TestDurationFieldWindow(t *testing.T) {
	var calls atomic.Int32
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.nago.ui.durationfield")
		cfg.RootView("page", func(wnd core.Window) core.View {
			state := core.StateOf[string](wnd, "duration")
			state.Observe(func(string) { calls.Add(1) })
			return ui.VStack(
				ui.DurationField("Dauer", state).Placeholder("1:30").SupportingText("Stunden und Minuten"),
				ui.Text("value="+state.Get()),
				ui.PrimaryButton(func() { state.Set("02:00"); state.Notify() }).Title("outside"),
			)
		})
	})
	w := app.Open(t, nil, "page")
	field := func() *proto.TextField {
		return w.Find(nagotest.Type[*proto.TextField]()).Node().Component.(*proto.TextField)
	}

	if f := field(); f.Label != "Dauer" || f.Placeholder != "1:30" || f.SupportingText != "Stunden und Minuten" || f.ErrorText != "" {
		t.Fatalf("field %q %q %q %q", f.Label, f.Placeholder, f.SupportingText, f.ErrorText)
	}

	steps := []struct {
		typed, value, shown string
		invalid             bool
		calls               int32
	}{
		{"0130", "1:30", "1:30", false, 1},
		{"1,5", "1:30", "1,5", false, 1}, // the same duration, no call
		{"130", "1:30", "130", false, 1},
		{"90 min", "1:30", "90 min", false, 1},
		{"2h", "2:00", "2h", false, 2},
		{"1:60", "1:60", "1:60", true, 3},
		{"", "", "", false, 4},
	}
	for _, s := range steps {
		w.Type(w.Find(nagotest.Type[*proto.TextField]()), s.typed)
		w.Find(nagotest.Text("value=" + s.value))
		f := field()
		if string(f.Value) != s.shown {
			t.Errorf("typed %q: shown %q, want %q", s.typed, f.Value, s.shown)
		}
		if (f.ErrorText != "") != s.invalid {
			t.Errorf("typed %q: error text %q", s.typed, f.ErrorText)
		}
		if n := calls.Load(); n != s.calls {
			t.Errorf("typed %q: %d calls, want %d", s.typed, n, s.calls)
		}
	}

	w.Click(w.Find(nagotest.Text("outside")))
	w.Find(nagotest.Text("value=02:00"))
	if f := field(); f.Value != "02:00" || f.ErrorText != "" {
		t.Errorf("a state set from outside: shown %q, error %q", f.Value, f.ErrorText)
	}
}

// TestDurationFieldErrorTextReplaces replaces the error text of the field by an own one, an empty text keeps it.
func TestDurationFieldErrorTextReplaces(t *testing.T) {
	for _, own := range []string{"", "Zu lang"} {
		app := nagotest.New(t, func(cfg *application.Configurator) {
			cfg.SetApplicationID("de.worldiety.nago.ui.durationfield.error")
			cfg.RootView("page", func(wnd core.Window) core.View {
				state := core.StateOf[string](wnd, "duration").Init(func() string { return "abc" })
				return ui.DurationField("Dauer", state).ErrorText(own).Disabled(own != "").Frame(ui.Frame{Width: ui.L200})
			})
		})
		w := app.Open(t, nil, "page")
		f := w.Find(nagotest.Type[*proto.TextField]()).Node().Component.(*proto.TextField)
		switch {
		case own == "" && (f.ErrorText == "" || bool(f.Disabled)):
			t.Errorf("no own error text: %q, disabled %v", f.ErrorText, bool(f.Disabled))
		case own != "" && (string(f.ErrorText) != own || !bool(f.Disabled)):
			t.Errorf("own error text: %q, disabled %v", f.ErrorText, f.Disabled)
		}
	}
}
