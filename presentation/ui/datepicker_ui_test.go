// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"strconv"
	"sync/atomic"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/xtime"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

// TestSingleDatePickerClear removes the date of an optional single date picker, like its button does: the state
// becomes the zero date and the picker shows no date.
func TestSingleDatePickerClear(t *testing.T) {
	var calls atomic.Int32
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.nago.ui.datepicker.clear")
		cfg.RootView("page", func(wnd core.Window) core.View {
			state := core.StateOf[xtime.Date](wnd, "day").Init(func() xtime.Date { return xtime.Date{Day: 9, Month: 12, Year: 2026} })
			state.Observe(func(xtime.Date) { calls.Add(1) })
			return ui.VStack(
				ui.SingleDatePicker("Tag", state.Get(), state).Optional(true),
				ui.Text("zero="+strconv.FormatBool(state.Get().IsZero())),
			)
		})
	})
	w := app.Open(t, nil, "page")
	picker := func() *proto.DatePicker {
		return w.Find(nagotest.Type[*proto.DatePicker]()).Node().Component.(*proto.DatePicker)
	}

	if p := picker(); !p.Optional || p.Value.Year != 2026 || p.Value.Month != 12 || p.Value.Day != 9 {
		t.Fatalf("picker optional %v, value %+v", p.Optional, p.Value)
	}
	w.Find(nagotest.Text("zero=false"))

	// the value, which the frontend sends for an empty date (CLEARED_DATE in datepickerClear.ts)
	w.Type(w.Find(nagotest.Type[*proto.DatePicker]()), `{"d":0,"m":0,"y":0}`)
	w.Find(nagotest.Text("zero=true"))
	if p := picker(); p.Value.Year != 0 || p.Value.Month != 0 || p.Value.Day != 0 {
		t.Errorf("the cleared picker shows %+v", p.Value)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d calls of the observers, want 1", n)
	}

	// a date can be chosen again afterwards
	w.Type(w.Find(nagotest.Type[*proto.DatePicker]()), `{"d":1,"m":1,"y":2027}`)
	w.Find(nagotest.Text("zero=false"))
	if p := picker(); p.Value.Year != 2027 || p.Value.Month != 1 || p.Value.Day != 1 {
		t.Errorf("the picker shows %+v", p.Value)
	}
}
