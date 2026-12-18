// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"errors"
	"slices"
	"sync"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/web/vuejs"
)

// maxDoing limits the tasks, which are in progress at the same time.
const maxDoing = 3

type task struct {
	id     string
	title  string
	note   string
	column string
}

// board keeps the tasks of all columns in a single slice, in which the order of a column is the one of its tasks.
type board struct {
	mutex sync.Mutex
	tasks []task
}

func (b *board) column(id string) []task {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	var res []task
	for _, t := range b.tasks {
		if t.column == id {
			res = append(res, t)
		}
	}
	return res
}

// move applies what the user did. The entry jumps back, if it returns an error, and the list shows the message.
func (b *board) move(m DragMove) error {
	if m.To == "doing" && m.From != m.To && len(b.column("doing")) >= maxDoing {
		return errors.New("Es sind schon drei Aufgaben in Arbeit.")
	}

	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.tasks = ApplyDragMove(b.tasks, func(t task) string { return t.id }, m)
	i := slices.IndexFunc(b.tasks, func(t task) bool { return t.id == m.Item })
	if i < 0 {
		return errors.New("Die Aufgabe gibt es nicht mehr.")
	}
	b.tasks[i].column = m.To
	return nil
}

func main() {
	data := &board{tasks: []task{
		{"1", "Angebot schreiben", "bis Freitag", "open"},
		{"2", "Kundin anrufen", "wegen des Termins", "open"},
		{"3", "Ersatzteile bestellen", "Lager prüfen, dann bestellen und den Liefertermin eintragen", "open"},
		{"4", "Rechnung prüfen", "", "open"},
		{"5", "Woche planen", "mit dem Team", "doing"},
		{"6", "Werkstatt aufräumen", "", "doing"},
	}}

	application.Configure(func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.tutorial.kanban")
		cfg.Serve(vuejs.Dist())

		cfg.RootView(".", func(wnd core.Window) core.View {
			agenda := core.AutoState[[]string](wnd).Init(func() []string {
				return []string{"Begrüßung", "Stand der Aufgaben", "Urlaubsplanung", "Verschiedenes"}
			})

			return VStack(
				Text("Aufgaben").Font(Title),
				Text("Karten lassen sich überall anfassen. Ein Klick auf den Griff öffnet ein Menü, mit der Tastatur geht es am Griff mit Alt und den Pfeiltasten."),
				DragScope("board", HStack(
					column("Offen", DragList("open", cards(data.column("open"))...)),
					// an error of OnMove limits the column
					column("In Arbeit", DragList("doing", cards(data.column("doing"))...)),
					// only a task in progress can be finished
					column("Erledigt", DragList("done", cards(data.column("done"))...).Accepts("doing")),
				).Gap(L16).Alignment(Top)).OnMove(data.move),

				Text("Tagesordnung").Font(Title),
				DragList("agenda", ForEach(agenda.Get(), func(point string) TDragItem {
					return DragItem(point, Text(point)).Fixed(point == "Begrüßung")
				})...).
					Gap(L8).
					Frame(Frame{Width: Full, MaxWidth: L400}).
					OnMove(func(m DragMove) error {
						agenda.Set(ApplyDragMove(agenda.Get(), func(point string) string { return point }, m))
						return nil
					}),
			).Gap(L16).Alignment(TopLeading).FullWidth().Padding(Padding{}.All(L16))
		})
	}).Run()
}

func column(title string, list TDragList) core.View {
	return VStack(
		Text(title).Font(TitleMedium),
		list.Label(title).Gap(L8).Empty(Text("Keine Aufgaben")),
	).
		Alignment(TopLeading).
		Gap(L8).
		BackgroundColor(M2).
		Border(Border{}.Radius(L12)).
		Padding(Padding{}.All(L12)).
		Frame(Frame{Width: L256})
}

func cards(tasks []task) []TDragItem {
	return ForEach(tasks, func(t task) TDragItem {
		card := VStack(
			HStack(Text(t.title).Font(TitleSmall), Spacer(), DragHandle()).FullWidth(),
			If(t.note != "", Text(t.note).Font(BodySmall)),
		).
			Alignment(TopLeading).
			BackgroundColor(ColorCardBody).
			Border(Border{}.Radius(L8)).
			Padding(Padding{}.All(L8)).
			Frame(Frame{}.FullWidth())

		return DragItem(t.id, card).Label(t.title).Kind(t.column)
	})
}
