// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/treeview"
)

func TestApplyDragMove(t *testing.T) {
	id := func(s string) string { return s }
	for _, tc := range []struct {
		move ui.DragMove
		want string
	}{
		{ui.DragMove{Item: "a", Before: "c"}, "bac"},
		{ui.DragMove{Item: "a"}, "bca"},
		{ui.DragMove{Item: "c", Before: "a"}, "cab"},
		{ui.DragMove{Item: "b", Before: "c"}, "abc"},
		{ui.DragMove{Item: "a", Before: "a"}, "bca"},
		// the neighbour or the item has gone
		{ui.DragMove{Item: "a", Before: "x"}, "bca"},
		{ui.DragMove{Item: "x", Before: "a"}, "abc"},
	} {
		items := []string{"a", "b", "c"}
		got := strings.Join(ui.ApplyDragMove(items, id, tc.move), "")
		if got != tc.want {
			t.Errorf("%+v: got %s, want %s", tc.move, got, tc.want)
		}
		if strings.Join(items, "") != "abc" {
			t.Errorf("%+v: the given slice has been changed: %v", tc.move, items)
		}
	}
}

// card is an entry of the board below.
type card struct {
	id, list, kind string
	fixed          bool
}

// dragBoard is a board with the lists todo (a, b, c and the fixed f), done (d), which accepts the kind ok, i.e. b only,
// and any (empty). The entry a contains the list sub with the entry s.
type dragBoard struct {
	cards []card
	moves []ui.DragMove
	// fail is the error of OnMove, and lazy leaves the cards as they are
	fail error
	lazy bool
}

func newDragBoard() *dragBoard {
	return &dragBoard{cards: []card{
		{id: "a", list: "todo"}, {id: "b", list: "todo", kind: "ok"}, {id: "c", list: "todo"}, {id: "f", list: "todo", fixed: true},
		{id: "d", list: "done"}, {id: "s", list: "sub"},
	}}
}

func (b *dragBoard) order(list string) string {
	var ids []string
	for _, c := range b.cards {
		if c.list == list {
			ids = append(ids, c.id)
		}
	}
	return strings.Join(ids, "")
}

func (b *dragBoard) list(id string) ui.TDragList {
	var items []ui.TDragItem
	for _, c := range b.cards {
		if c.list != id {
			continue
		}
		var content core.View = ui.Text(c.id)
		if c.id == "a" {
			content = ui.VStack(ui.HStack(ui.DragHandle().Content(ui.Text("grip")), content), b.list("sub"))
		}
		items = append(items, ui.DragItem(c.id, content).Label("card "+c.id).Kind(c.kind).Fixed(c.fixed))
	}
	return ui.DragList(id, items...).Label("list " + id)
}

func (b *dragBoard) onMove(m ui.DragMove) error {
	b.moves = append(b.moves, m)
	if b.fail != nil || b.lazy {
		return b.fail
	}
	i := slices.IndexFunc(b.cards, func(c card) bool { return c.id == m.Item })
	b.cards[i].list = m.To
	b.cards = ui.ApplyDragMove(b.cards, func(c card) string { return c.id }, m)
	return nil
}

func openDragView(t *testing.T, view func(wnd core.Window) core.View) *nagotest.Window {
	t.Helper()
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.dragtest")
		cfg.RootView("drag", func(wnd core.Window) core.View {
			renders := core.StateOf[int](wnd, "renders")
			return ui.VStack(
				ui.PrimaryButton(func() { renders.Set(renders.Get() + 1) }).Title("RENDER"),
				view(wnd),
			)
		})
	})
	return app.Open(t, nil, "drag", nagotest.StaleRetries(0))
}

func openDragBoard(t *testing.T, b *dragBoard) *nagotest.Window {
	return openDragView(t, func(wnd core.Window) core.View {
		return ui.DragScope("board", ui.HStack(
			b.list("todo"), b.list("done").Accepts("ok"), b.list("any").Empty(ui.Text("nothing")).Slot(ui.Text("here")),
		)).OnMove(b.onMove)
	})
}

func dragScopeOf(w *nagotest.Window) *proto.DragScope {
	return w.Find(nagotest.Type[*proto.DragScope]()).Node().Component.(*proto.DragScope)
}

func dragJSON(seq, seen int, item, from, to, before string) string {
	return fmt.Sprintf(`{"seq":%d,"seen":%d,"item":%q,"from":%q,"to":%q,"before":%q}`, seq, seen, item, from, to, before)
}

func TestDragListTree(t *testing.T) {
	w := openDragBoard(t, newDragBoard())

	scope := dragScopeOf(w)
	if scope.Id != "board" || scope.Input == 0 {
		t.Fatalf("unexpected scope: %+v", scope)
	}

	todo := w.Find(nagotest.ID("todo")).Node().Component.(*proto.DragList)
	if todo.Label != "list todo" || bool(todo.Restricted) || len(todo.Items) != 4 || todo.Frame.Width != "100%" {
		t.Fatalf("unexpected list: %+v", todo)
	}
	if a := todo.Items[0]; a.Id != "a" || a.Label != "card a" || bool(a.Fixed) || !bool(a.OwnHandle) {
		t.Fatalf("unexpected entry with its own handle: %+v", a)
	}
	if b := todo.Items[1]; b.Kind != "ok" || bool(b.OwnHandle) {
		t.Fatalf("unexpected entry: %+v", b)
	}
	if !todo.Items[3].Fixed {
		t.Fatal("the entry f must be fixed")
	}
	if h := w.Find(nagotest.Type[*proto.DragHandle]()).Node().Component.(*proto.DragHandle); h.Item != "a" || h.Content == nil {
		t.Fatalf("unexpected grip: %+v", h)
	}

	done := w.Find(nagotest.ID("done")).Node().Component.(*proto.DragList)
	if !bool(done.Restricted) || !slices.Equal(done.Accepts, proto.Strings{"ok"}) {
		t.Fatalf("unexpected list: %+v", done)
	}
	if empty := w.Find(nagotest.ID("any")).Node().Component.(*proto.DragList); empty.Empty == nil || empty.Slot == nil || len(empty.Items) != 0 {
		t.Fatalf("unexpected list: %+v", empty)
	}
}

func TestDragMove(t *testing.T) {
	b := newDragBoard()
	w := openDragBoard(t, b)
	board := func() nagotest.Selection { return w.Find(nagotest.ID("board")) }

	w.DragMove(board(), "a", "todo", "c")
	w.DragMove(board(), "b", "done", "")
	w.DragMove(board(), "s", "any", "")
	w.DragMove(board(), "c", "sub", "")

	want := []ui.DragMove{
		{Item: "a", From: "todo", To: "todo", Before: "c"},
		{Item: "b", From: "todo", To: "done"},
		{Item: "s", From: "sub", To: "any"},
		{Item: "c", From: "todo", To: "sub"},
	}
	if !slices.Equal(b.moves, want) {
		t.Fatalf("got %v, want %v", b.moves, want)
	}
	for list, order := range map[string]string{"todo": "af", "done": "db", "any": "s", "sub": "c"} {
		if got := b.order(list); got != order {
			t.Errorf("list %s: got %s, want %s", list, got, order)
		}
	}
	if scope := dragScopeOf(w); scope.Ack != 4 || scope.Message != "" {
		t.Fatalf("unexpected acknowledgement: %d %q", scope.Ack, scope.Message)
	}
}

func TestDragMoveRejected(t *testing.T) {
	// the window of a test is German
	outdated := "Die Liste hat sich inzwischen geändert. Bitte verschieben Sie den Eintrag noch einmal."
	for _, tc := range []struct {
		name                   string
		item, from, to, before string
		moves                  int
		message                string
	}{
		{"passes", "b", "todo", "done", "d", 1, ""},
		{"unknown item", "x", "todo", "done", "d", 0, outdated},
		{"fixed item", "f", "todo", "todo", "a", 0, outdated},
		{"another list has it", "b", "any", "done", "d", 0, outdated},
		{"unknown target", "b", "todo", "x", "", 0, outdated},
		{"unknown neighbour", "b", "todo", "done", "x", 0, outdated},
		{"neighbour of another list", "b", "todo", "done", "c", 0, outdated},
		{"before itself", "b", "todo", "todo", "b", 0, outdated},
		{"kind is not accepted", "c", "todo", "done", "d", 0, outdated},
		{"kind does not matter within its list", "d", "done", "done", "", 0, ""},
		{"into itself", "a", "todo", "sub", "", 0, outdated},
		{"no change", "b", "todo", "todo", "c", 0, ""},
		{"no change at the end", "s", "sub", "sub", "", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newDragBoard()
			w := openDragBoard(t, b)
			w.DragSend(dragScopeOf(w), dragJSON(1, 0, tc.item, tc.from, tc.to, tc.before))

			scope := dragScopeOf(w)
			if len(b.moves) != tc.moves || scope.Ack != 1 || string(scope.Message) != tc.message {
				t.Fatalf("moves %v, ack %d, message %q", b.moves, scope.Ack, scope.Message)
			}
			if tc.message != "" && string(scope.MessageList) != tc.to {
				t.Fatalf("the message belongs to %s, not to %s", tc.to, scope.MessageList)
			}
		})
	}
}

func TestDragMoveSequence(t *testing.T) {
	b := newDragBoard()
	w := openDragBoard(t, b)
	scope := dragScopeOf(w)

	// the same action twice, a former one and no json
	w.DragSend(scope, dragJSON(5, 0, "a", "todo", "todo", "c"))
	w.DragSend(scope, dragJSON(5, 0, "a", "todo", "todo", "c"))
	w.DragSend(scope, dragJSON(3, 0, "b", "todo", "todo", ""))
	w.DragSend(scope, "{")
	if len(b.moves) != 1 || dragScopeOf(w).Ack != 5 {
		t.Fatalf("moves %v, ack %d", b.moves, dragScopeOf(w).Ack)
	}
}

func TestDragMoveMessage(t *testing.T) {
	b := newDragBoard()
	w := openDragBoard(t, b)
	scope := dragScopeOf(w)

	b.fail = errors.New("not allowed")
	w.DragSend(scope, dragJSON(1, 0, "b", "todo", "done", ""))
	if s := dragScopeOf(w); s.Message != "not allowed" || s.MessageList != "done" {
		t.Fatalf("got the message %q at %q", s.Message, s.MessageList)
	}

	// the user made these before the message came: one fails, because the first one did, and one passes
	b.fail = nil
	w.DragSend(scope, dragJSON(2, 0, "b", "done", "any", ""))
	w.DragSend(scope, dragJSON(3, 0, "c", "todo", "any", ""))
	if s := dragScopeOf(w); s.Message != "not allowed" || s.MessageList != "done" || s.Ack != 3 {
		t.Fatalf("got the message %q at %q", s.Message, s.MessageList)
	}

	// it stays for a render and goes with the next move
	w.Click(w.Find(nagotest.Label("RENDER")))
	if s := dragScopeOf(w); s.Message != "not allowed" {
		t.Fatalf("got the message %q", s.Message)
	}
	w.DragMove(w.Find(nagotest.ID("board")), "b", "any", "c")
	if s := dragScopeOf(w); s.Message != "" || b.order("any") != "bc" {
		t.Fatalf("got the message %q and the order %s", s.Message, b.order("any"))
	}
}

func TestDragListOnItsOwn(t *testing.T) {
	var moves []ui.DragMove
	items := []string{"1", "2", "3"}
	w := openDragView(t, func(wnd core.Window) core.View {
		return ui.DragList("tasks", ui.ForEach(items, func(s string) ui.TDragItem { return ui.DragItem(s, ui.Text(s)) })...).
			OnMove(func(m ui.DragMove) error {
				moves = append(moves, m)
				items = ui.ApplyDragMove(items, func(s string) string { return s }, m)
				return nil
			})
	})

	w.DragMove(w.Find(nagotest.ID("tasks")), "3", "tasks", "1")
	if want := []ui.DragMove{{Item: "3", From: "tasks", To: "tasks", Before: "1"}}; !slices.Equal(moves, want) || strings.Join(items, "") != "312" {
		t.Fatalf("got %v and %v", moves, items)
	}
}

func TestDragListInvalid(t *testing.T) {
	var moves []ui.DragMove
	text := func(id string) ui.TDragItem { return ui.DragItem(id, ui.Text("text "+id)) }
	w := openDragView(t, func(wnd core.Window) core.View {
		return ui.DragScope("board", ui.VStack(
			ui.DragList("one", text("a"), text("a"), text(""), text("b")),
			ui.DragList("one", text("c")),
			ui.DragList("", text("d")),
		)).OnMove(func(m ui.DragMove) error {
			moves = append(moves, m)
			return nil
		})
	})

	var got []string
	for _, n := range w.FindAll(nagotest.Type[*proto.DragList]()).Nodes() {
		list := n.Component.(*proto.DragList)
		for _, item := range list.Items {
			got = append(got, fmt.Sprintf("%s:%s:%v", list.Id, item.Id, item.Fixed))
		}
	}
	want := []string{"one:a:false", "one::true", "one::true", "one:b:false", "::true", "::true"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	w.DragMove(w.Find(nagotest.ID("board")), "b", "one", "a")
	if len(moves) != 1 {
		t.Fatalf("got %v", moves)
	}
}

// TestDragScopeKeepsKeys checks, that a click on a former tree still finds its action within a scope, see
// core.MountKeyedCallback.
func TestDragScopeKeepsKeys(t *testing.T) {
	clicks := 0
	w := openDragView(t, func(wnd core.Window) core.View {
		row := ui.HStack(ui.Text("open")).ID("row").Action(func() { clicks++ })
		return ui.DragList("tasks", ui.DragItem("1", row), ui.DragItem("2", ui.Text("2"))).OnMove(func(ui.DragMove) error { return nil })
	})

	former := w.Find(nagotest.ID("row"))
	// a move renders without a callback of the former tree, which would be the cause
	w.DragMove(w.Find(nagotest.ID("tasks")), "1", "tasks", "")
	w.Click(former)
	if clicks != 1 {
		t.Fatalf("got %d clicks", clicks)
	}
}

func TestDragLayout(t *testing.T) {
	for _, tc := range []struct {
		layout  ui.DragLayout
		want    proto.DragLayout
		columns proto.Uint
		width   proto.Length
	}{
		{ui.DragLayout{}, proto.DragLayoutColumn, 0, ""},
		{ui.DragColumn(), proto.DragLayoutColumn, 0, ""},
		{ui.DragRow(), proto.DragLayoutRow, 0, ""},
		{ui.DragWrap(), proto.DragLayoutWrap, 0, ""},
		{ui.DragGrid(3), proto.DragLayoutGrid, 3, ""},
		{ui.DragGrid(0), proto.DragLayoutGrid, 1, ""},
		{ui.DragTiles(ui.L160), proto.DragLayoutGrid, 0, "10rem"},
	} {
		w := openDragView(t, func(wnd core.Window) core.View { return ui.DragList("l").Layout(tc.layout) })
		got := w.Find(nagotest.ID("l")).Node().Component.(*proto.DragList)
		if got.Layout != tc.want || got.Columns != tc.columns || got.ColumnWidth != tc.width {
			t.Errorf("%+v: got %v with %d columns of %q", tc.layout, got.Layout, got.Columns, got.ColumnWidth)
		}
	}
}

// dragTree is a tree of folders. The top contains the open folder x with the open folder y in it, the closed folder z,
// the folder pics, which only takes the kind pic, and the files a and p, which is a pic. The folder x contains b, too.
type dragTree struct {
	dragBoard
	opened []string
}

func newDragTree() *dragTree {
	return &dragTree{dragBoard: dragBoard{cards: []card{
		{id: "x", list: "top"}, {id: "z", list: "top"}, {id: "pics", list: "top"}, {id: "a", list: "top"}, {id: "p", list: "top", kind: "pic"},
		{id: "y", list: "x"}, {id: "b", list: "x"}, {id: "c", list: "y"},
	}}}
}

func (b *dragTree) list(id string) ui.TDragList {
	var items []ui.TDragItem
	for _, c := range b.cards {
		if c.list != id {
			continue
		}
		var content core.View = ui.Text(c.id)
		if c.id == "x" || c.id == "y" {
			content = ui.VStack(content, b.list(c.id))
		}
		item := ui.DragItem(c.id, content).Kind(c.kind).DropInto(slices.Contains([]string{"x", "y", "z", "pics"}, c.id))
		if c.id == "pics" {
			item = item.Accepts("pic")
		}
		if c.id == "z" {
			item = item.OnOpen(func() { b.opened = append(b.opened, c.id) })
		}
		items = append(items, item)
	}
	return ui.DragList(id, items...)
}

func openDragTree(t *testing.T, b *dragTree) *nagotest.Window {
	return openDragView(t, func(wnd core.Window) core.View {
		return ui.DragScope("tree", b.list("top")).OnMove(b.onMove)
	})
}

func TestDragInto(t *testing.T) {
	b := newDragTree()
	w := openDragTree(t, b)
	tree := func() nagotest.Selection { return w.Find(nagotest.ID("tree")) }

	items := w.Find(nagotest.ID("top")).Node().Component.(*proto.DragList).Items
	if z := items[1]; !bool(z.Into) || bool(z.Restricted) || z.Open == 0 {
		t.Fatalf("unexpected folder: %+v", z)
	}
	if pics := items[2]; !bool(pics.Restricted) || !slices.Equal(pics.Accepts, proto.Strings{"pic"}) || pics.Open != 0 {
		t.Fatalf("unexpected folder: %+v", pics)
	}
	if a := items[3]; a.Into {
		t.Fatalf("unexpected file: %+v", a)
	}

	w.DragOpen(tree(), "z")
	if !slices.Equal(b.opened, []string{"z"}) {
		t.Fatalf("opened %v", b.opened)
	}

	w.DragMove(tree(), "a", "z", "")
	w.DragMove(tree(), "p", "pics", "")
	w.DragMove(tree(), "c", "x", "y")
	w.DragMove(tree(), "x", "z", "")
	want := []ui.DragMove{
		{Item: "a", From: "top", To: "z"},
		{Item: "p", From: "top", To: "pics"},
		{Item: "c", From: "y", To: "x", Before: "y"},
		{Item: "x", From: "top", To: "z"},
	}
	if !slices.Equal(b.moves, want) {
		t.Fatalf("got %v, want %v", b.moves, want)
	}
	if got := b.order("z"); got != "ax" {
		t.Fatalf("z contains %s", got)
	}
}

func TestDragIntoRejected(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		item, from, to, before string
		moves                  int
		list                   string
	}{
		{"into a closed folder", "a", "top", "z", "", 1, ""},
		{"into an open folder", "a", "top", "x", "", 1, ""},
		{"between the content of an open folder", "a", "top", "x", "b", 1, ""},
		{"out of a folder", "c", "y", "top", "z", 1, ""},
		{"the last one into its own folder", "b", "x", "x", "", 0, ""},
		{"to the end of its own folder", "y", "x", "x", "", 1, ""},
		{"the kind is accepted", "p", "top", "pics", "", 1, ""},
		{"the kind is not accepted", "a", "top", "pics", "", 0, "top"},
		{"no folder", "a", "top", "b", "", 0, "x"},
		{"a neighbour in a closed folder", "a", "top", "z", "b", 0, "top"},
		{"into itself", "z", "top", "z", "", 0, "top"},
		{"into its own list", "x", "top", "x", "", 0, "x"},
		{"into a folder within", "x", "top", "y", "", 0, "y"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newDragTree()
			w := openDragTree(t, b)
			w.DragSend(dragScopeOf(w), dragJSON(1, 0, tc.item, tc.from, tc.to, tc.before))

			scope := dragScopeOf(w)
			if len(b.moves) != tc.moves || scope.Ack != 1 || string(scope.MessageList) != tc.list || (scope.Message != "") != (tc.list != "") {
				t.Fatalf("moves %v, message %q at %q", b.moves, scope.Message, scope.MessageList)
			}
		})
	}
}

// TestDragIntoSequence makes several moves before the next render, so that the lists of the last one are not enough.
func TestDragIntoSequence(t *testing.T) {
	for _, tc := range []struct {
		name  string
		moves [][4]string
		want  int
	}{
		{"a folder into one, which was in it", [][4]string{{"y", "x", "top", ""}, {"x", "top", "y", ""}}, 2},
		{"two folders into each other", [][4]string{{"x", "top", "z", ""}, {"z", "top", "x", ""}}, 1},
		{"two folders into each other at a depth", [][4]string{{"x", "top", "z", ""}, {"z", "top", "y", ""}}, 1},
		{"twice into a closed folder", [][4]string{{"a", "top", "z", ""}, {"a", "z", "z", ""}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newDragTree()
			// without a change of any state, the window does not render in between
			b.lazy = true
			w := openDragView(t, func(wnd core.Window) core.View {
				scope := ui.DragScope("tree", b.list("top")).OnMove(b.onMove)
				return ui.VStack(scope, ui.PrimaryButton(func() {
					input := core.StateOf[string](wnd, "nago.drag.tree.input")
					for i, m := range tc.moves {
						input.Set(dragJSON(i+1, 0, m[0], m[1], m[2], m[3]))
						input.Notify()
					}
				}).Title("MOVES"))
			})
			w.Click(w.Find(nagotest.Label("MOVES")))
			if len(b.moves) != tc.want {
				t.Fatalf("got %v", b.moves)
			}
		})
	}
}

func TestTreeViewOnMove(t *testing.T) {
	type node = treeview.Node[string, int]
	leaf := func(id int) *node { return &node{ID: id, Label: fmt.Sprint("n", id)} }
	root := &node{Children: []*node{
		{ID: 1, Label: "n1", Expandable: true, Children: []*node{leaf(11), leaf(12)}},
		{ID: 2, Label: "n2", Children: []*node{leaf(21)}},
		{ID: 3, Label: "n3", Expandable: true},
		leaf(4),
	}}
	var text func(n *node) string
	text = func(n *node) string {
		var sb strings.Builder
		for _, c := range n.Children {
			fmt.Fprint(&sb, c.ID)
			if len(c.Children) > 0 {
				fmt.Fprintf(&sb, "(%s)", text(c))
			}
			sb.WriteString(" ")
		}
		return strings.TrimSpace(sb.String())
	}

	var expanded map[int]bool
	var fail error
	w := openDragView(t, func(wnd core.Window) core.View {
		state := core.AutoState[treeview.TreeStateModel[int]](wnd).Init(func() treeview.TreeStateModel[int] {
			return treeview.TreeStateModel[int]{Expanded: map[int]bool{1: true, 3: true}}
		})
		expanded = state.Get().Expanded
		return ui.VStack(treeview.TreeView(root, state).OnMove(func(m treeview.Move[string, int]) error {
			if fail == nil {
				m.Apply()
			}
			return fail
		})).ID("tree")
	})
	tree := func() nagotest.Selection { return w.Find(nagotest.Type[*proto.DragScope]()) }
	const top = "nago.treeview.root"

	for _, tc := range []struct{ item, to, before, want string }{
		{"4", top, "1", "4 1(11 12) 2(21) 3"},
		{"12", top, "", "4 1(11) 2(21) 3 12"},
		{"4", "1", "11", "1(4 11) 2(21) 3 12"},
		{"12", "3", "", "1(4 11) 2(21) 3(12)"},
		{"1", "2", "", "2(21 1(4 11)) 3(12)"},
	} {
		w.DragMove(tree(), tc.item, tc.to, tc.before)
		if got := text(root); got != tc.want {
			t.Fatalf("%s to %s before %q: got %s, want %s", tc.item, tc.to, tc.before, got, tc.want)
		}
	}

	// holding a node over a collapsed one shows its children, from where they can be moved
	if expanded[2] {
		t.Fatal("the node 2 must be collapsed")
	}
	w.DragOpen(tree(), "2")
	w.DragMove(tree(), "11", "2", "21")
	if got, want := text(root), "2(11 21 1(4)) 3(12)"; got != want || !expanded[2] {
		t.Fatalf("got %s, want %s", got, want)
	}

	fail = errors.New("no")
	w.DragMove(tree(), "11", "3", "")
	if got := tree().Node().Component.(*proto.DragScope); got.Message != "no" {
		t.Fatalf("got the message %q", got.Message)
	}
}
