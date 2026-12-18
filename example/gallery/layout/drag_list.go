// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"fmt"

	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/hero/outline"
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

	app.Register("drag-tiles", func(wnd core.Window) core.View {
		photos := core.AutoState[[]string](wnd).Init(func() []string {
			return []string{"Lighthouse", "Harbor", "Dunes", "Ferry", "Market", "Bridge", "Garden"}
		})

		return DragList("photos", ForEach(photos.Get(), func(photo string) TDragItem {
			return DragItem(photo, HStack(DragHandle(), Text(photo)).
				BackgroundColor(ColorCardBody).
				Border(Border{}.Radius(L8)).
				Frame(Frame{Width: Full, Height: L80}),
			)
		})...).
			Layout(DragTiles(L144)).
			Gap(L12).
			Frame(Frame{Width: L560}).
			OnMove(func(m DragMove) error {
				photos.Set(ApplyDragMove(photos.Get(), func(photo string) string { return photo }, m))
				return nil
			})
	})

	app.Register("drag-into", func(wnd core.Window) core.View {
		type file struct {
			name   string
			folder string
			isDir  bool
		}
		files := core.AutoState[[]file](wnd).Init(func() []file {
			return []file{
				{name: "Offers", isDir: true},
				{name: "Invoices", isDir: true},
				{name: "Floor plan.png"},
				{name: "Notes.txt"},
				{name: "Price list.csv"},
				{name: "March.pdf", folder: "Invoices"},
			}
		})

		list := DragList("desk").Gap(L4).Frame(Frame{Width: L400})
		for _, f := range files.Get() {
			if f.folder != "" {
				continue
			}
			icon, label := icons.DocumentText, f.name
			if f.isDir {
				icon = icons.Folder
				label = fmt.Sprintf("%s (%d)", f.name, countIf(files.Get(), func(o file) bool { return o.folder == f.name }))
			}
			row := HStack(ImageIcon(icon), Text(label)).Gap(L8).Alignment(Leading).FullWidth()
			list = list.Append(DragItem(f.name, row).DropInto(f.isDir))
		}

		return list.OnMove(func(m DragMove) error {
			moved := ApplyDragMove(files.Get(), func(f file) string { return f.name }, m)
			for i := range moved {
				if moved[i].name == m.Item && m.To != "desk" {
					moved[i].folder = m.To
				}
			}
			files.Set(moved)
			return nil
		})
	})
}

func countIf[T any](items []T, fn func(T) bool) int {
	count := 0
	for _, item := range items {
		if fn(item) {
			count++
		}
	}
	return count
}
