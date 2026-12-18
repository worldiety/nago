// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

//gostrict:header
package ui

import (
	"go.wdy.de/nago/pkg/gostrict/std/js"
	nui "go.wdy.de/nago/presentation/ui"
)

// DragMove is a move of an entry by the user, like ui.DragMove of nago: the entry Item of the list From shall stand in
// the list To before the entry Before, or at the end of the list, if Before is empty. From and To are the same, if only
// the order changes. If the user dropped the entry into another one, To is the id of that entry, see TDragItem.DropInto.
type DragMove struct {
	Item, From, To, Before string
}

// TDragItem is an entry of a drag list, see DragItem.
type TDragItem struct{ ref js.Ref }

// DragItem returns an entry of a drag list, like ui.DragItem of nago. The id must be unique within all lists, between
// which the user can move entries. The grip stands before the content, unless the content contains a DragHandle.
//
//gostrict:host
func DragItem(id string, content View) TDragItem {
	return TDragItem{ref: wrap(nui.DragItem(id, viewOf(content)))}
}

// Label sets the name of the entry for its grip, the menu and a screen reader.
//
//gostrict:host
func (c TDragItem) Label(label string) TDragItem {
	return TDragItem{ref: wrap(get[nui.TDragItem](c.ref).Label(label))}
}

// Kind sets the kind of the entry, see TDragList.Accepts and TDragItem.Accepts.
//
//gostrict:host
func (c TDragItem) Kind(kind string) TDragItem {
	return TDragItem{ref: wrap(get[nui.TDragItem](c.ref).Kind(kind))}
}

// Fixed entries cannot be moved, but the user can still move others before and behind them.
//
//gostrict:host
func (c TDragItem) Fixed(fixed bool) TDragItem {
	return TDragItem{ref: wrap(get[nui.TDragItem](c.ref).Fixed(fixed))}
}

// DropInto tells, that the entry takes others, e.g. because it is a folder. The user drops them onto its middle, and
// DragMove.To is the id of the entry. To show what is in there, put a DragList with the same id into its content.
//
//gostrict:host
func (c TDragItem) DropInto(into bool) TDragItem {
	return TDragItem{ref: wrap(get[nui.TDragItem](c.ref).DropInto(into))}
}

// Accepts limits the entries, which can be dropped into this one, to those with one of the kinds.
//
//gostrict:host
func (c TDragItem) Accepts(kinds ...string) TDragItem {
	return TDragItem{ref: wrap(get[nui.TDragItem](c.ref).Accepts(kinds...))}
}

// OnOpen calls fn, once the user holds a dragged entry over this one for about a second, e.g. to expand a folder.
//
//gostrict:host
//gostrict:calls later
func (c TDragItem) OnOpen(fn func()) TDragItem {
	return TDragItem{ref: wrap(get[nui.TDragItem](c.ref).OnOpen(fn))}
}

// DragLayout tells, how a drag list arranges its entries, see TDragList.Layout.
type DragLayout struct{ ref js.Ref }

// DragColumn arranges the entries one below the other, each with the width of the list. This is the default.
//
//gostrict:host
func DragColumn() DragLayout {
	return DragLayout{ref: wrap(nui.DragColumn())}
}

// DragRow arranges the entries side by side in a single row, each with its own width, e.g. the columns of a board.
//
//gostrict:host
func DragRow() DragLayout {
	return DragLayout{ref: wrap(nui.DragRow())}
}

// DragWrap arranges the entries side by side, each with its own size, and continues in the next row, e.g. for tags.
//
//gostrict:host
func DragWrap() DragLayout {
	return DragLayout{ref: wrap(nui.DragWrap())}
}

// DragGrid arranges the entries in a grid with the number of columns, which share the width of the list equally.
//
//gostrict:host
func DragGrid(columns int32) DragLayout {
	return DragLayout{ref: wrap(nui.DragGrid(int(columns)))}
}

// DragTiles arranges the entries in a grid with as many columns as fit, each at least as wide as the given width.
//
//gostrict:host
func DragTiles(minWidth Length) DragLayout {
	return DragLayout{ref: wrap(nui.DragTiles(nui.Length(minWidth)))}
}

// TDragList contains entries, whose order the user changes by dragging, see DragList.
type TDragList struct{ ref js.Ref }

func (TDragList) isView() {}

// DragList returns a list, whose entries the user moves with the mouse, a finger, the keyboard or the menu of the grip,
// like ui.DragList of nago. Set OnMove for a list on its own, or wrap several lists into a DragScope to move entries
// between them. By default, it has the full width.
//
//gostrict:host
func DragList(id string, items ...TDragItem) TDragList {
	return TDragList{ref: wrap(nui.DragList(id, dragItemsOf(items)...))}
}

// Append appends entries to the list, also several times, e.g. one in each pass of a loop. It returns a new list; the
// receiver stays unchanged.
//
//gostrict:host
func (c TDragList) Append(items ...TDragItem) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).Append(dragItemsOf(items)...))}
}

// Label sets the name of the list for the menu of the grip and for a screen reader, e.g. the title of the column.
//
//gostrict:host
func (c TDragList) Label(label string) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).Label(label))}
}

// Layout sets, how the list arranges its entries: DragColumn, which is the default, DragRow, DragWrap, DragGrid or
// DragTiles.
//
//gostrict:host
func (c TDragList) Layout(layout DragLayout) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).Layout(get[nui.DragLayout](layout.ref)))}
}

// Gap sets the space between two entries.
//
//gostrict:host
func (c TDragList) Gap(gap Length) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).Gap(nui.Length(gap)))}
}

// Accepts limits the entries, which can be moved here from another list, to those with one of the kinds, see
// TDragItem.Kind. Without any kind, the list accepts none.
//
//gostrict:host
func (c TDragList) Accepts(kinds ...string) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).Accepts(kinds...))}
}

// Empty sets the view, which the list shows without any entry.
//
//gostrict:host
func (c TDragList) Empty(view View) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).Empty(viewOf(view)))}
}

// Slot sets the view, which fills the free place, at which the dragged entry will stand.
//
//gostrict:host
func (c TDragList) Slot(view View) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).Slot(viewOf(view)))}
}

// Frame sets the size of the list.
//
//gostrict:host
func (c TDragList) Frame(frame Frame) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).Frame(frame.nago()))}
}

// OnMove calls fn with each move of an entry of a list on its own, see TDragScope.OnMove.
//
//gostrict:host
//gostrict:calls later
func (c TDragList) OnMove(fn func(m DragMove) error) TDragList {
	return TDragList{ref: wrap(get[nui.TDragList](c.ref).OnMove(dragMoveOf(fn)))}
}

// TDragHandle is the place of the grip within an entry, see DragHandle.
type TDragHandle struct{ ref js.Ref }

func (TDragHandle) isView() {}

// DragHandle returns the place of the grip within the content of a DragItem, e.g. inside of a card.
//
//gostrict:host
func DragHandle() TDragHandle {
	return TDragHandle{ref: wrap(nui.DragHandle())}
}

// Content sets the view of the grip, e.g. an icon, instead of the dots.
//
//gostrict:host
func (c TDragHandle) Content(view View) TDragHandle {
	return TDragHandle{ref: wrap(get[nui.TDragHandle](c.ref).Content(viewOf(view)))}
}

// TDragScope connects all drag lists within its content, see DragScope.
type TDragScope struct{ ref js.Ref }

func (TDragScope) isView() {}

// DragScope connects each DragList within the content, so that the user can move entries also from one list to another,
// e.g. between the columns of a Kanban board, like ui.DragScope of nago. The id must be unique within the window.
//
//gostrict:host
func DragScope(id string, content View) TDragScope {
	return TDragScope{ref: wrap(nui.DragScope(id, viewOf(content)))}
}

// OnMove calls fn with each move of an entry. The client already shows the entry at its new place, so fn applies the
// move, before it returns, otherwise the entry jumps back. An error is shown in the list, to which the user moved it.
//
//gostrict:host
//gostrict:calls later
func (c TDragScope) OnMove(fn func(m DragMove) error) TDragScope {
	return TDragScope{ref: wrap(get[nui.TDragScope](c.ref).OnMove(dragMoveOf(fn)))}
}
