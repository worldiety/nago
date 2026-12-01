// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"fmt"
	"slices"

	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/weekcal"
)

func init() {
	app.Register("week-calendar", func(wnd core.Window) core.View {
		events := core.AutoState[[]weekcal.Event](wnd).Init(func() []weekcal.Event {
			return []weekcal.Event{
				{ID: "1", Day: 0, From: 9 * 60, To: 10*60 + 30, Title: "Planning", Text: "Room 2"},
				{ID: "2", Day: 1, From: 11 * 60, To: 12 * 60, Title: "Review", Color: "#c62828"},
				{ID: "3", Day: 2, From: 12 * 60, To: 13 * 60, Title: "Lunch", Fixed: true},
				{ID: "4", Day: 3, From: 8*60 + 30, To: 10 * 60, Title: "Workshop"},
				{ID: "5", Day: 3, From: 9 * 60, To: 11 * 60, Title: "Support", Color: "#2e7d32"},
			}
		})

		return weekcal.WeekCalendar("week",
			weekcal.Day{Title: "Monday", Subtitle: "Nov 3", Today: true},
			weekcal.Day{Title: "Tuesday", Subtitle: "Nov 4"},
			weekcal.Day{Title: "Wednesday", Subtitle: "Nov 5"},
			weekcal.Day{Title: "Thursday", Subtitle: "Nov 6"},
			weekcal.Day{Title: "Friday", Subtitle: "Nov 7"},
		).
			Append(events.Get()...).
			Range(8*60, 14*60).
			Now(0, 10*60+45).
			OnSelect(func(s weekcal.Span) error {
				e := weekcal.Event{ID: fmt.Sprint(len(events.Get()) + 1), Day: s.Day, From: s.From, To: s.To, Title: "New"}
				events.Set(append(slices.Clone(events.Get()), e))
				return nil
			}).
			OnMove(func(m weekcal.Move) error {
				list := slices.Clone(events.Get())
				i := slices.IndexFunc(list, func(e weekcal.Event) bool { return e.ID == m.ID })
				if i < 0 {
					return fmt.Errorf("event %s not found", m.ID)
				}
				list[i].Day, list[i].From, list[i].To = m.Day, m.From, m.To
				events.Set(list)
				return nil
			}).
			Frame(Frame{Width: L880})
	})
}
