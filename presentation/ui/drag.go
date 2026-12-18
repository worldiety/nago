// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"encoding/json"
	"errors"
	"log/slog"
	"slices"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"golang.org/x/text/language"
)

// StrDragOutdated is the message of a list, if the entry or its new place has gone in the meantime.
var StrDragOutdated = i18n.MustString(
	"nago.drag.outdated",
	i18n.Values{
		language.German:  "Die Liste hat sich inzwischen geändert. Bitte verschieben Sie den Eintrag noch einmal.",
		language.English: "The list has changed in the meantime. Please move the entry again.",
	},
	i18n.LocalizationHint("This text is shown in a list, if the user moved an entry, which somebody else removed or moved at the same time."),
)

// DragMove is a move of an entry by the user. The place names the neighbour instead of an index, so that it is still
// right, if somebody else inserted an entry in the meantime. See also [ApplyDragMove].
type DragMove struct {
	// Item is the id of the moved entry.
	Item string
	// From is the id of the list, which contained the entry.
	From string
	// To is the id of the list, which shall contain the entry. It is the same as From, if only the order changes. If the
	// user dropped the entry into another one, it is the id of that entry, see [TDragItem.DropInto].
	To string
	// Before is the id of the entry, before which the moved one shall stand, or empty for the end of the list.
	Before string
}

// ApplyDragMove returns the items in their order after the move. The given slice stays unchanged. If the neighbour does
// not exist, the item moves to the end. The slice may contain the items of a single list or of all lists of a
// [DragScope], as long as the caller changes the list of the item on its own, if [DragMove.To] differs.
func ApplyDragMove[T any](items []T, id func(T) string, m DragMove) []T {
	i := slices.IndexFunc(items, func(t T) bool { return id(t) == m.Item })
	if i < 0 {
		return items
	}

	item := items[i]
	res := slices.Delete(slices.Clone(items), i, i+1)
	if m.Before != "" {
		if at := slices.IndexFunc(res, func(t T) bool { return id(t) == m.Before }); at >= 0 {
			return slices.Insert(res, at, item)
		}
	}

	return append(res, item)
}

// TDragItem is an entry of a [DragList].
type TDragItem struct {
	id      string
	label   string
	kind    string
	fixed   bool
	into    bool
	limit   dragLimit
	onOpen  func()
	content core.View
}

// DragItem creates an entry of a [DragList]. The id must be unique within all lists, between which the user can move
// entries. The grip stands before the content, unless the content contains a [DragHandle].
func DragItem(id string, content core.View) TDragItem {
	return TDragItem{id: id, content: content}
}

// Label sets the name of the entry, which the grip, its menu and a screen reader use. Without it, they use the text of
// the content.
func (c TDragItem) Label(label string) TDragItem {
	c.label = label
	return c
}

// Kind sets the kind of the entry, e.g. its status. See [TDragList.Accepts] and [TDragItem.Accepts].
func (c TDragItem) Kind(kind string) TDragItem {
	c.kind = kind
	return c
}

// Fixed entries cannot be moved, but the user can still move others before and behind them.
func (c TDragItem) Fixed(fixed bool) TDragItem {
	c.fixed = fixed
	return c
}

// DropInto tells, that the entry takes others, e.g. because it is a folder. The user drops them onto its middle, while
// its edges still belong to the list, so that others can be moved before and behind it. [DragMove.To] is then the id of
// the entry, and the dropped one goes to the end of its content.
//
// To show that content, e.g. in a tree, put a [DragList] with the same id into the content of the entry, below its row.
// [DragMove.To] is the same in both cases. The entry cannot be moved into itself, also not at any depth.
func (c TDragItem) DropInto(into bool) TDragItem {
	c.into = into
	return c
}

// Accepts limits the entries, which can be dropped into this one, to those with one of the kinds, like
// [TDragList.Accepts]. By default, an entry with [TDragItem.DropInto] takes any other one.
func (c TDragItem) Accepts(kinds ...string) TDragItem {
	c.limit = dragLimit{restricted: true, kinds: kinds}
	return c
}

// OnOpen is invoked, once the user holds a dragged entry over this one for about a second, e.g. to expand a folder, so
// that the user reaches what is in there without a second drag. Set it only, while there is something to open.
func (c TDragItem) OnOpen(fn func()) TDragItem {
	c.onOpen = fn
	return c
}

// dragLimit are the kinds of the entries, which a list or an entry accepts.
type dragLimit struct {
	restricted bool
	kinds      []string
}

func (l dragLimit) accepts(kind string) bool {
	return !l.restricted || slices.Contains(l.kinds, kind)
}

// DragLayout tells, how a [DragList] arranges its entries. The zero value is [DragColumn].
type DragLayout struct {
	arrange proto.DragLayout
	columns int
	width   Length
}

// DragColumn arranges the entries one below the other, each with the width of the list. This is the default.
func DragColumn() DragLayout {
	return DragLayout{}
}

// DragRow arranges the entries side by side in a single row, each with its own width, e.g. the columns of a board, which
// the user can sort as well. Put the list into a horizontal [ScrollView], if they may not fit.
func DragRow() DragLayout {
	return DragLayout{arrange: proto.DragLayoutRow}
}

// DragWrap arranges the entries side by side, each with its own size, and continues in the next row, e.g. for tags.
func DragWrap() DragLayout {
	return DragLayout{arrange: proto.DragLayoutWrap}
}

// DragGrid arranges the entries in a grid with the number of columns, which share the width of the list equally.
func DragGrid(columns int) DragLayout {
	return DragLayout{arrange: proto.DragLayoutGrid, columns: max(columns, 1)}
}

// DragTiles arranges the entries in a grid with as many columns as fit into the list, each at least as wide as the given
// width. So a phone shows fewer of them than a large window.
func DragTiles(minWidth Length) DragLayout {
	return DragLayout{arrange: proto.DragLayoutGrid, width: minWidth}
}

// TDragList is a layout component (Drag List).
// It contains entries, whose order the user changes by dragging. Each point of the list is a place to drop: the entries
// make space, where the dragged one will stand. See [DragList].
type TDragList struct {
	id     string
	label  string
	items  []TDragItem
	layout DragLayout
	gap    Length
	limit  dragLimit
	empty  core.View
	slot   core.View
	frame  Frame
	onMove func(m DragMove) error
}

// DragList creates a list, whose entries the user moves with the mouse, a pen, a finger (at the grip at once, elsewhere
// after holding it for half a second), the keyboard (the alt and an arrow key at the grip, then enter) or the menu,
// which a click on the grip opens. By default, it has the full width.
//
// Set [TDragList.OnMove] for a list on its own. To move entries between lists, wrap all of them into a [DragScope],
// within which the id must be unique. Without any OnMove, the list shows its entries without a grip.
//
// The entries stand one below the other, see [TDragList.Layout] for a grid. An entry can also be a folder, see
// [TDragItem.DropInto].
func DragList(id string, items ...TDragItem) TDragList {
	return TDragList{id: id, items: items, frame: Frame{Width: Full}}
}

// Append appends entries to the list, also several times, e.g. in a loop.
func (c TDragList) Append(items ...TDragItem) TDragList {
	c.items = append(slices.Clip(c.items), items...)
	return c
}

// Label sets the name of the list for the menu of the grip and for a screen reader, e.g. the title of the column.
func (c TDragList) Label(label string) TDragList {
	c.label = label
	return c
}

// Layout sets, how the list arranges its entries: [DragColumn], which is the default, [DragRow], [DragWrap], [DragGrid]
// or [DragTiles]. In a row or a grid, each entry gets the height of the largest one beside it. Its content fills that,
// if its [Frame] has the height [Full].
func (c TDragList) Layout(layout DragLayout) TDragList {
	c.layout = layout
	return c
}

// Gap sets the space between two entries. It does not need to be large enough for a drop.
func (c TDragList) Gap(gap Length) TDragList {
	c.gap = gap
	return c
}

// Accepts limits the entries, which can be moved here from another list, to those with one of the kinds, see
// [TDragItem.Kind]. By default, the list accepts any entry of the [DragScope], and without any kind none. The entries of
// the list itself can always be moved within it.
func (c TDragList) Accepts(kinds ...string) TDragList {
	c.limit = dragLimit{restricted: true, kinds: kinds}
	return c
}

// Empty sets the view, which the list shows without any entry.
func (c TDragList) Empty(view core.View) TDragList {
	c.empty = view
	return c
}

// Slot sets the view, which fills the free place, at which the dragged entry will stand, e.g. with the shape and the
// colors of the entries. It gets the size of the dragged entry. By default, the place has a dashed border in the accent
// color of the theme.
func (c TDragList) Slot(view core.View) TDragList {
	c.slot = view
	return c
}

// Frame sets the size of the list. It needs no height for an empty list: while the user drags, the space below a list
// belongs to it as well, down to the end of the longest one of the [DragScope].
func (c TDragList) Frame(frame Frame) TDragList {
	c.frame = frame
	return c
}

// OnMove is invoked with each move of an entry, see [TDragScope.OnMove]. It makes the list independent of any
// surrounding [DragScope].
func (c TDragList) OnMove(fn func(m DragMove) error) TDragList {
	c.onMove = fn
	return c
}

func (c TDragList) Render(ctx core.RenderContext) core.RenderNode {
	if c.onMove != nil {
		fn := c.onMove
		c.onMove = nil
		scope := DragScope(c.id, c).OnMove(fn).render(ctx)
		// the id belongs to the list
		scope.Id = ""
		return scope
	}

	dc, ok := ctx.(dragContext)
	if !ok {
		dc = dragContext{RenderContext: ctx, lists: newDragLists()}
	}

	listID := c.id
	if err := dc.lists.add(c, dc.owner); err != nil {
		// a programming error of the application: the entries are still shown, but cannot be moved
		slog.Error("invalid drag list", "scope", dc.lists.scope, "list", c.id, "err", err)
		listID = ""
	}

	items := make(proto.DragItems, 0, len(c.items))
	for _, item := range c.items {
		id := item.id
		if listID == "" {
			id = ""
		} else if err := dc.lists.addItem(listID, item); err != nil {
			slog.Error("invalid drag item", "scope", dc.lists.scope, "list", c.id, "item", item.id, "err", err)
			id = ""
		}

		handle := false
		ic := dragContext{RenderContext: dc.RenderContext, lists: dc.lists, owner: dc.owner, item: id, handle: &handle}
		if id != "" {
			ic.owner = id
		}
		content := render(ic, item.content)

		var open proto.Ptr
		if item.onOpen != nil && id != "" {
			open = ctx.MountCallback(item.onOpen)
		}

		items = append(items, proto.DragItem{
			Id:         proto.Str(id),
			Label:      proto.Str(item.label),
			Kind:       proto.Str(item.kind),
			Fixed:      proto.Bool(item.fixed || id == ""),
			Content:    content,
			OwnHandle:  proto.Bool(handle),
			Into:       proto.Bool(item.into && id != ""),
			Restricted: proto.Bool(item.limit.restricted),
			Accepts:    proto.NewStrings(item.limit.kinds),
			Open:       open,
		})
	}

	return &proto.DragList{
		Id:          proto.Str(listID),
		Label:       proto.Str(c.label),
		Items:       items,
		Layout:      c.layout.arrange,
		Columns:     proto.Uint(c.layout.columns),
		ColumnWidth: c.layout.width.ora(),
		Gap:         c.gap.ora(),
		Restricted:  proto.Bool(c.limit.restricted),
		Accepts:     proto.NewStrings(c.limit.kinds),
		Empty:       render(ctx, c.empty),
		Slot:        render(ctx, c.slot),
		Frame:       c.frame.ora(),
	}
}

// TDragHandle is the place of the grip within an entry, see [DragHandle].
type TDragHandle struct {
	content core.View
}

// DragHandle is the place of the grip within the content of a [DragItem], e.g. inside of a card. The user drags the
// entry by it, and a click opens the menu. Without it, the grip stands before the content. It shows nothing, if the
// entry cannot be moved.
func DragHandle() TDragHandle {
	return TDragHandle{}
}

// Content sets the view of the grip, e.g. an icon, instead of the dots. It takes no action of its own, because a click on
// the grip opens the menu.
func (c TDragHandle) Content(view core.View) TDragHandle {
	c.content = view
	return c
}

func (c TDragHandle) Render(ctx core.RenderContext) core.RenderNode {
	dc, ok := ctx.(dragContext)
	if !ok || dc.handle == nil {
		return &proto.DragHandle{}
	}

	*dc.handle = true
	return &proto.DragHandle{Item: proto.Str(dc.item), Content: render(ctx, c.content)}
}

// TDragScope is a component (Drag Scope), which connects all lists within its content. See [DragScope].
type TDragScope struct {
	id      string
	content core.View
	onMove  func(m DragMove) error
}

// DragScope connects each [DragList] within the content, at any depth, so that the user can move entries also from one
// list to another, e.g. between the columns of a Kanban board or the folders of a tree. It does not affect the layout of
// the content. The id must be unique within the window, because the scope keeps the moves in states derived from it.
func DragScope(id string, content core.View) TDragScope {
	return TDragScope{id: id, content: content}
}

// OnMove is invoked with each move of an entry. The scope does not trust the client: the move fits to the lists of the
// last render of the window, e.g. the target accepts the entry, and it does change something.
//
// The client already shows the entry at its new place, so the function must have applied the move, when it returns,
// e.g. by [ApplyDragMove]. Otherwise, the entry jumps back. An error is shown in the list, to which the user moved the
// entry, until the next move.
func (c TDragScope) OnMove(fn func(m DragMove) error) TDragScope {
	c.onMove = fn
	return c
}

func (c TDragScope) Render(ctx core.RenderContext) core.RenderNode {
	return c.render(ctx)
}

func (c TDragScope) render(ctx core.RenderContext) *proto.DragScope {
	wnd := ctx.Window()
	lists := newDragLists()
	lists.scope = c.id

	prefix := "nago.drag." + c.id
	ack := core.StateOf[int64](wnd, prefix+".ack")
	msg := core.StateOf[dragMessage](wnd, prefix+".message")

	var input proto.Ptr
	if c.onMove != nil {
		input = core.StateOf[string](wnd, prefix+".input").Observe(func(raw string) {
			c.handle(wnd, raw, lists, ack, msg)
		}).Ptr()
	}

	return &proto.DragScope{
		Id:          proto.Str(c.id),
		Content:     render(dragContext{RenderContext: ctx, lists: lists}, c.content),
		Input:       input,
		Ack:         proto.Int(ack.Get()),
		Message:     proto.Str(msg.Get().Text),
		MessageList: proto.Str(msg.Get().List),
	}
}

// dragMessage tells, why the move with the number Seq has been rejected.
type dragMessage struct {
	Seq  int64
	List string
	Text string
}

// dragAction is written by the client into the input state.
type dragAction struct {
	Seq int64 `json:"seq"`
	// Seen is the number, which the client saw acknowledged, when the user made the move.
	Seen   int64  `json:"seen"`
	Item   string `json:"item"`
	From   string `json:"from"`
	To     string `json:"to"`
	Before string `json:"before"`
}

// handle checks a move of the client against the lists of the last render and passes it to the application. The number
// tells the client, that the move has been processed, also if it has been rejected. A number, which is not greater than
// the acknowledged one, has been processed already.
func (c TDragScope) handle(wnd core.Window, raw string, lists *dragLists, ack *core.State[int64], msg *core.State[dragMessage]) {
	var a dragAction
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return
	}

	if a.Seq <= ack.Get() {
		return
	}
	ack.Set(a.Seq)

	// the user may make further moves before the answer to the first one, which must not hide its message
	if msg.Get().Seq <= a.Seen {
		msg.Set(dragMessage{})
	}
	reject := func(text string) {
		if msg.Get().Text == "" {
			msg.Set(dragMessage{Seq: a.Seq, List: lists.shown(a.To), Text: text})
		}
	}

	m := DragMove{Item: a.Item, From: a.From, To: a.To, Before: a.Before}
	if !lists.allows(m) {
		reject(StrDragOutdated.Get(wnd))
		return
	}

	if lists.next(m.Item) == m.Before && m.From == m.To {
		return
	}

	if err := c.onMove(m); err != nil {
		reject(dragErrorText(err))
		return
	}

	// the next move may arrive before the next render
	lists.apply(m)
}

func dragErrorText(err error) string {
	var localized std.LocalizedError
	if errors.As(err, &localized) {
		if localized.Description() != "" {
			return localized.Description()
		}
		return localized.Title()
	}

	return err.Error()
}

// dragContext is the context of the views within a [DragScope], in which each list registers itself.
type dragContext struct {
	core.RenderContext
	lists *dragLists
	// owner is the innermost entry, which contains the view
	owner string
	// item is the entry, whose content is rendered, or empty, if it is invalid. Handle is set, if it contains a grip
	item   string
	handle *bool
}

// MountKeyedCallback keeps the feature of the wrapped context, see [core.MountKeyedCallback].
func (c dragContext) MountKeyedCallback(key core.CallbackKey, f func()) proto.Ptr {
	return core.MountKeyedCallback(c.RenderContext, key, f)
}

// dragLists are the lists of a [DragScope] in the last render.
type dragLists struct {
	scope string
	lists map[string]*dragListEntries
	items map[string]dragEntry
}

type dragListEntries struct {
	limit dragLimit
	// owner is the innermost entry, whose content contains the list
	owner string
	items []string
}

type dragEntry struct {
	// list contains the entry. It is the id of another entry, if the user dropped it there since the last render.
	list  string
	kind  string
	fixed bool
	into  bool
	limit dragLimit
}

func newDragLists() *dragLists {
	return &dragLists{lists: map[string]*dragListEntries{}, items: map[string]dragEntry{}}
}

func (l *dragLists) add(list TDragList, owner string) error {
	if list.id == "" {
		return errors.New("the id is empty")
	}

	if _, ok := l.lists[list.id]; ok {
		return errors.New("the id is not unique within the drag scope")
	}

	l.lists[list.id] = &dragListEntries{limit: list.limit, owner: owner}
	return nil
}

func (l *dragLists) addItem(list string, item TDragItem) error {
	if item.id == "" {
		return errors.New("the id is empty")
	}

	if _, ok := l.items[item.id]; ok {
		return errors.New("the id is not unique within the drag scope")
	}

	l.items[item.id] = dragEntry{list: list, kind: item.kind, fixed: item.fixed, into: item.into, limit: item.limit}
	l.lists[list].items = append(l.lists[list].items, item.id)
	return nil
}

// allows tells, whether the user can make the move.
func (l *dragLists) allows(m DragMove) bool {
	item, ok := l.items[m.Item]
	if !ok || item.fixed || item.list != m.From || m.Before == m.Item || l.within(m.To, m.Item) {
		return false
	}

	if to, ok := l.lists[m.To]; ok && (m.To == m.From || to.limit.accepts(item.kind)) {
		return m.Before == "" || slices.Contains(to.items, m.Before)
	}

	// an entry, which takes others, has the same id as the list with its content, if that is shown at all
	into, ok := l.items[m.To]
	return ok && into.into && m.Before == "" && (m.To == m.From || into.limit.accepts(item.kind))
}

// within tells, whether the list or the entry with the id to is the item or somewhere within it.
func (l *dragLists) within(to, item string) bool {
	for to != "" {
		owner := to
		if list, ok := l.lists[to]; ok {
			owner = list.owner
		}
		if owner == item {
			return true
		}
		to = l.items[owner].list
	}

	return false
}

// shown returns the list, which the user sees at the target of a move: the list itself or the one with the entry, into
// which the user dropped another one.
func (l *dragLists) shown(to string) string {
	if _, ok := l.lists[to]; !ok {
		if into, ok := l.items[to]; ok {
			return into.list
		}
	}

	return to
}

// next returns the entry behind the item or "" at the end of its list.
func (l *dragLists) next(item string) string {
	list, ok := l.lists[l.items[item].list]
	if !ok {
		return ""
	}

	if i := slices.Index(list.items, item); i+1 < len(list.items) {
		return list.items[i+1]
	}

	return ""
}

func (l *dragLists) apply(m DragMove) {
	if from, ok := l.lists[m.From]; ok {
		from.items = slices.DeleteFunc(from.items, func(id string) bool { return id == m.Item })
	}

	if to, ok := l.lists[m.To]; ok {
		at := len(to.items)
		if m.Before != "" {
			at = slices.Index(to.items, m.Before)
		}
		to.items = slices.Insert(to.items, at, m.Item)
	}

	item := l.items[m.Item]
	item.list = m.To
	l.items[m.Item] = item
}
