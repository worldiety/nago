// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"errors"
	"fmt"
	"slices"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/hero/outline"
	. "go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/treeview"
	"go.wdy.de/nago/web/vuejs"
)

type (
	// node is a folder, if it is expandable, or a file. Its ID is unique among all of them.
	node = treeview.Node[struct{}, string]
	move = treeview.Move[struct{}, string]
)

// apply does what the user wants. The entry jumps back, if it returns an error, and the list shows the message.
func apply(m move) error {
	if m.To.ID == "archive" && m.Node.Expandable {
		return errors.New("Ins Archiv kommen nur einzelne Dateien.")
	}
	m.Apply()
	return nil
}

func files() *node {
	folder := func(id, label string, children ...*node) *node {
		return &node{ID: id, Label: label, Icon: icons.Folder, Expandable: true, Children: children}
	}
	file := func(id, label string) *node {
		return &node{ID: id, Label: label, Icon: icons.DocumentText}
	}

	return folder("", "Ablage",
		folder("offers", "Angebote", file("1", "Bäckerei Lange.pdf"), file("2", "Autohaus Meier.pdf")),
		folder("bills", "Rechnungen", folder("2025", "2025", file("3", "Januar.pdf")), file("4", "Mahnung.pdf")),
		folder("archive", "Archiv"),
		file("5", "Grundriss.png"),
		file("6", "Notizen.txt"),
		file("7", "Preisliste.csv"),
		file("8", "Vertrag.pdf"),
	)
}

func main() {
	application.Configure(func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.tutorial.file_manager")
		cfg.Serve(vuejs.Dist())

		cfg.RootView(".", func(wnd core.Window) core.View {
			// each window has its own files, which outlive a rendering
			root := core.AutoState[*node](wnd).Init(files).Get()
			state := core.AutoState[treeview.TreeStateModel[string]](wnd).Init(func() treeview.TreeStateModel[string] {
				return treeview.TreeStateModel[string]{Expanded: map[string]bool{"offers": true}}
			})

			return VStack(
				Text("Ablage").Font(Title),
				Text("Wer einen Eintrag auf einen Ordner zieht, legt ihn hinein. Dazwischen ändert sich nur die Reihenfolge."),
				HStack(
					// the tree expands a folder, over which the user holds an entry
					treeview.TreeView(root, state).OnMove(apply).Frame(Frame{Width: L320}),
					tiles(root).Frame(Frame{MinWidth: L320}.Grow()),
				).Gap(L32).Alignment(Top).FullWidth(),
			).Gap(L16).Alignment(TopLeading).FullWidth().Padding(Padding{}.All(L16))
		})
	}).Run()
}

// tiles shows the files and folders at the top in a grid with as many columns as fit.
func tiles(root *node) TDragList {
	// child returns nil, if the id is empty
	child := func(id string) *node {
		i := slices.IndexFunc(root.Children, func(n *node) bool { return id != "" && n.ID == id })
		if i < 0 {
			return nil
		}
		return root.Children[i]
	}

	return DragList("tiles", ForEach(root.Children, func(n *node) TDragItem {
		return DragItem(n.ID, tile(n)).Label(n.Label).DropInto(n.Expandable)
	})...).
		Layout(DragTiles(L160)).
		Gap(L12).
		OnMove(func(m DragMove) error {
			// the user drops an entry between the others of the list, or into a folder
			to := root
			if m.To != m.From {
				to = child(m.To)
			}
			return apply(move{Node: child(m.Item), From: root, To: to, Before: child(m.Before)})
		})
}

func tile(n *node) core.View {
	note := "Datei"
	if n.Expandable {
		note = fmt.Sprintf("%d Einträge", len(n.Children))
	}

	return VStack(
		HStack(ImageIcon(n.Icon), Spacer(), DragHandle()).FullWidth(),
		Text(n.Label).Font(TitleSmall),
		Text(note).Font(BodySmall),
	).
		Alignment(TopLeading).
		Gap(L4).
		BackgroundColor(ColorCardBody).
		Border(Border{}.Radius(L12)).
		Padding(Padding{}.All(L12)).
		Frame(Frame{Width: Full, Height: Full})
}
