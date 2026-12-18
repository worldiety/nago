// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"errors"
	"reflect"
	"testing"

	nui "go.wdy.de/nago/presentation/ui"
)

// TestDrag compares the lists of the mirror with those of nago.
func TestDrag(t *testing.T) {
	list := DragList("open", DragItem("a", Text("A")).Label("a").Kind("k").Fixed(true))
	got := Core(DragScope("board", HStack(
		list.Append(DragItem("b", HStack(DragHandle().Content(Text("grip")), Text("B")))).Label("Open").Gap(L8).Accepts("k", "l").Empty(Text("none")).Slot(Text("here")).Frame(Frame{Width: L200}),
		list,
	)))

	nlist := nui.DragList("open", nui.DragItem("a", nui.Text("A")).Label("a").Kind("k").Fixed(true))
	want := nui.DragScope("board", nui.HStack(
		nlist.Append(nui.DragItem("b", nui.HStack(nui.DragHandle().Content(nui.Text("grip")), nui.Text("B")))).Label("Open").Gap(nui.L8).Accepts("k", "l").Empty(nui.Text("none")).Slot(nui.Text("here")).Frame(nui.Frame{Width: nui.L200}),
		nlist,
	))

	if !reflect.DeepEqual(got, want) {
		t.Errorf("scope = %+v, want %+v", got, want)
	}

	// a callback is not comparable
	DragItem("z", Text("Z")).OnOpen(func() {})
	for layout, nlayout := range map[DragLayout]nui.DragLayout{
		DragColumn(): nui.DragColumn(), DragRow(): nui.DragRow(), DragWrap(): nui.DragWrap(), DragGrid(3): nui.DragGrid(3), DragTiles(L160): nui.DragTiles(nui.L160),
	} {
		got := Core(DragList("files", DragItem("f", Text("F")).DropInto(true).Accepts("k")).Layout(layout))
		want := nui.DragList("files", nui.DragItem("f", nui.Text("F")).DropInto(true).Accepts("k")).Layout(nlayout)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("list = %+v, want %+v", got, want)
		}
	}

	failed := errors.New("failed")
	var moved DragMove
	if err := dragMoveOf(func(m DragMove) error { moved = m; return failed })(nui.DragMove{Item: "i", From: "f", To: "t", Before: "b"}); err != failed {
		t.Errorf("err = %v", err)
	}
	if moved != (DragMove{Item: "i", From: "f", To: "t", Before: "b"}) {
		t.Errorf("move = %+v", moved)
	}
}
