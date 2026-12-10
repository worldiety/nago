// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"context"
	"slices"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/gostrict/engine/vm"
	"go.wdy.de/nago/pkg/gostrict/lib/ui"
	"go.wdy.de/nago/pkg/gostrict/lib/ui/internal/booking"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// TestBooking books a duration natively, in goja and in the vm with the views, which wokoda asked for: the dropdown
// lists the options appended in a loop in their order, the segmented control chooses one value, the duration field
// reads 130 as 1:30, the optional date is removed again, the custom buttons of the dialog keep it open or close it
// after their result, and the banner keeps the line break of its message. All three render the same tree after each
// step.
func TestBooking(t *testing.T) {
	in := loadDir(t, "internal/booking")
	inVM := loadWith(t, "internal/booking", new(vm.Engine))
	renders := map[string]func(wnd core.Window) core.View{
		"native": func(wnd core.Window) core.View { return ui.Core(booking.Render(ui.WindowOf(wnd))) },
		"goja":   func(wnd core.Window) core.View { return ui.Render(context.Background(), in, "Render", wnd) },
		"vm":     func(wnd core.Window) core.View { return ui.Render(context.Background(), inVM, "Render", wnd) },
	}

	var want []string
	for _, name := range []string{"native", "goja", "vm"} {
		t.Run(name, func(t *testing.T) {
			app := nagotest.New(t, func(cfg *application.Configurator) {
				cfg.SetApplicationID(core.ApplicationID("de.worldiety.gostrict.booking." + name))
				cfg.RootView("booking", renders[name])
			})
			w := app.Open(t, nil, "booking")
			got := []string{treeOf(t, w)}
			w.Find(nagotest.Text("  day ohne Tag "))

			// W-U25: the options of the dropdown, appended one by one
			sel := w.Find(nagotest.Type[*proto.Select]()).Node().Component.(*proto.Select)
			var options []string
			for _, o := range sel.Options {
				options = append(options, string(o.Value)+"="+string(o.Label))
			}
			if want := []string{"Alpha=Projekt Alpha", "Beta=Projekt Beta", "Gamma=Projekt Gamma"}; !slices.Equal(options, want) {
				t.Errorf("options %v, want %v", options, want)
			}
			w.Type(w.Find(nagotest.Label("Projekt")), "Beta")

			// W-U14a: 130 is one and a half hours
			w.Type(w.Find(nagotest.Label("Dauer")), "130")
			w.Find(nagotest.Text("Beta 1:30 day ohne Tag "))

			// W-U14b: one segment is chosen at a time
			w.Click(w.Find(nagotest.Text("Woche")))
			w.Find(nagotest.Text("Beta 1:30 week ohne Tag "))
			if p := pressedButtons(w); p["Woche"] != "true" || p["Tag"] != "false" || p["Monat"] != "false" || p["Jahr"] != "false" {
				t.Errorf("pressed %v", p)
			}
			got = append(got, treeOf(t, w))

			// W-U28: an optional date is set and removed again
			w.Type(w.Find(nagotest.Type[*proto.DatePicker]()), `{"d":9,"m":12,"y":2026}`)
			w.Find(nagotest.Text("Beta 1:30 week mit Tag "))
			w.Type(w.Find(nagotest.Type[*proto.DatePicker]()), `{"d":0,"m":0,"y":0}`)
			w.Find(nagotest.Text("Beta 1:30 week ohne Tag "))
			if p := w.Find(nagotest.Type[*proto.DatePicker]()).Node().Component.(*proto.DatePicker); !p.Optional || p.Value.Year != 0 {
				t.Errorf("date picker optional %v, value %+v", p.Optional, p.Value)
			}

			// W-U27: a custom button, whose function returns false, keeps the dialog open, true closes it
			w.Click(w.Find(nagotest.Text("Buchen")))
			w.Click(w.Find(nagotest.Text("Prüfen")))
			w.Find(nagotest.Text("Beta 1:30 week ohne Tag geprüft"))
			w.Find(nagotest.Text("Jetzt buchen"))
			got = append(got, treeOf(t, w))
			w.Click(w.Find(nagotest.Text("Jetzt buchen")))
			w.Find(nagotest.Text("Beta 1:30 week ohne Tag gebucht"))
			w.FindAll(nagotest.Text("Jetzt buchen")).None()

			// W-U26: the banner keeps the line break
			msg := w.Find(nagotest.Text("Projekt Beta\nDauer 1:30")).Node().Component.(*proto.TextView)
			if msg.WhiteSpace != proto.WhiteSpacePreWrap {
				t.Errorf("the message of the banner has the white space %v, want pre-wrap", msg.WhiteSpace)
			}
			got = append(got, treeOf(t, w))

			if want == nil {
				want = got
				return
			}
			for i := range want {
				if normalize(got[i]) != normalize(want[i]) {
					t.Fatalf("%s renders another tree %d:\n%s", name, i, firstDiff(got[i], want[i]))
				}
			}
		})
	}
}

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
