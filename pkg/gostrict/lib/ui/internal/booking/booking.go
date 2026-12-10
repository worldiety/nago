// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package booking is a program, which books a duration on a project with the views of lib/ui, which wokoda asked
// for: a dropdown filled from a list, a segmented control, a duration field, an optional date, a dialog with buttons
// of its own and a banner with several lines. It is part of the test of the package.
package booking

import (
	"go.wdy.de/nago/pkg/gostrict/lib/ui"
	"go.wdy.de/nago/pkg/gostrict/std/list"
)

// projects stands for the rows of a table in the database.
var projects = list.Freeze(list.Of("Alpha", "Beta", "Gamma"))

// Render renders the window.
func Render(wnd ui.Window) ui.View {
	project := ui.StringStateOf(wnd, "project")
	period := ui.StringStateOf(wnd, "period").Init(func() string { return "day" })
	duration := ui.StringStateOf(wnd, "duration")
	day := ui.DateStateOf(wnd, "day")
	confirm := ui.BoolStateOf(wnd, "confirm")
	booked := ui.StringStateOf(wnd, "booked")

	choice := ui.Dropdown("Projekt", project.Get()).InputValue(project).SupportingText("aus der Datenbank")
	for _, p := range projects.All() {
		choice = choice.Append(ui.DropdownOption{Value: p, Label: "Projekt " + p})
	}

	periods := ui.SegmentedControl("Zeitraum", period,
		ui.SegmentedOption{Value: "day", Label: "Tag"},
		ui.SegmentedOption{Value: "week", Label: "Woche"},
	).Append(ui.SegmentedOption{Value: "month", Label: "Monat"}).
		Append(ui.SegmentedOption{Value: "year", Label: "Jahr", Disabled: true}).
		SupportingText("Wie weit zurück").
		Disabled(false).
		Frame(ui.Frame{}.FullWidth())

	when := "ohne Tag"
	if day.Get().Year != 0 {
		when = "mit Tag"
	}

	status := project.Get() + " " + duration.Get() + " " + period.Get() + " " + when + " " + booked.Get()

	return ui.VStack(
		choice,
		periods,
		ui.DurationField("Dauer", duration).
			SupportingText("Stunden und Minuten, etwa 1:30 oder 1,5").
			ErrorText("").
			Placeholder("1:30").
			Disabled(false).
			Frame(ui.Frame{Width: ui.L200}),
		ui.SingleDatePicker("Tag", day.Get(), day).Optional(true),
		ui.Text(status),
		ui.PrimaryButton(func() { confirm.Set(true) }).Title("Buchen"),
		ui.AlertDialog("Buchen?", ui.Text("Die Buchung geht an das Projekt."), confirm,
			ui.AlertCancel(func() { booked.Set("abgebrochen") }),
			ui.AlertCustom("Prüfen", ui.ButtonStyleSecondary, func() bool {
				booked.Set("geprüft")
				return false
			}),
			ui.AlertCustom("Jetzt buchen", ui.ButtonStylePrimary, func() bool {
				booked.Set("gebucht")
				return true
			}),
		),
		ui.AlertBanner("Gebucht", "Projekt "+project.Get()+"\nDauer "+duration.Get()).Intent(ui.AlertIntentSuccess).
			Frame(ui.Frame{}.FullWidth()),
	).Alignment(ui.Leading).Gap(ui.L16)
}
