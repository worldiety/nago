// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
)

func init() {
	app.Register("drag-list", func(wnd core.Window) core.View {
		steps := core.AutoState[[]string](wnd).Init(func() []string {
			return []string{"Check the order", "Pack the goods", "Print the label", "Hand over to the carrier"}
		})

		return DragList("steps", ForEach(steps.Get(), func(step string) TDragItem {
			return DragItem(step, Text(step))
		})...).
			Gap(L8).
			Frame(Frame{Width: L320}).
			OnMove(func(m DragMove) error {
				steps.Set(ApplyDragMove(steps.Get(), func(step string) string { return step }, m))
				return nil
			})
	})

	app.Register("drag-scope", func(wnd core.Window) core.View {
		type task struct{ id, title, column string }
		tasks := core.AutoState[[]task](wnd).Init(func() []task {
			return []task{
				{"1", "Write the offer", "open"},
				{"2", "Call the customer", "open"},
				{"3", "Order the parts", "open"},
				{"4", "Plan the week", "doing"},
			}
		})

		column := func(id, title string) core.View {
			list := DragList(id).Label(title).Gap(L8).Empty(Text("No tasks"))
			for _, t := range tasks.Get() {
				if t.column == id {
					list = list.Append(DragItem(t.id, HStack(Text(t.title), Spacer(), DragHandle()).
						BackgroundColor(ColorCardBody).
						Border(Border{}.Radius(L8)).
						Padding(Padding{}.All(L8)).
						Frame(Frame{}.FullWidth()),
					).Label(t.title))
				}
			}
			return VStack(Text(title).Font(TitleMedium), list).
				Alignment(TopLeading).
				Gap(L8).
				BackgroundColor(M2).
				Border(Border{}.Radius(L12)).
				Padding(Padding{}.All(L12)).
				Frame(Frame{Width: L256})
		}

		return DragScope("board", HStack(
			column("open", "Open"),
			column("doing", "In progress"),
			column("done", "Done"),
		).Gap(L16).Alignment(Top)).
			OnMove(func(m DragMove) error {
				moved := ApplyDragMove(tasks.Get(), func(t task) string { return t.id }, m)
				for i := range moved {
					if moved[i].id == m.Item {
						moved[i].column = m.To
					}
				}
				tasks.Set(moved)
				return nil
			})
	})
}
