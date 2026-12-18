// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest

import (
	"encoding/json"
	"slices"
	"time"

	"go.wdy.de/nago/presentation/proto"
)

// DragMove moves an entry of a ui.DragList, like the user does with the pointer, the keyboard or the menu of the grip.
// It stands before the entry with the id before then, or at the end of the list, if before is empty. The selection is
// the list, its ui.DragScope or any component within. The target is a list or an entry, which takes others, see
// ui.TDragItem.DropInto. The test fails, if the user cannot make the move, e.g. because the entry is fixed or the list
// does not accept it. The window settles afterward. An error of OnMove is the Message of the [proto.DragScope].
func (w *Window) DragMove(s Selection, item, to, before string) {
	w.t.Helper()

	start := time.Now()
	w.act(s, func(s Selection) proto.NagoEvent {
		scope := w.dragScopeOf(s)
		if scope.Input == 0 {
			w.t.Fatalf("nagotest: %s: nothing can be moved without OnMove", s.matcher)
		}

		var from, target *proto.DragList
		var entry, into proto.DragItem
		for _, list := range dragListsOf(scope) {
			if string(list.Id) == to {
				target = list
			}
			for _, it := range list.Items {
				if string(it.Id) == item {
					from, entry = list, it
				}
				if string(it.Id) == to && bool(it.Into) {
					into = it
				}
			}
		}

		// an entry has the same id as the list with its content, if that is shown
		if target == nil && into.Id != "" {
			target = &proto.DragList{Id: into.Id, Restricted: into.Restricted, Accepts: into.Accepts}
		}

		switch {
		case from == nil:
			w.t.Fatalf("nagotest: %s: there is no entry %q", s.matcher, item)
		case bool(entry.Fixed):
			w.t.Fatalf("nagotest: %s: the entry %q is fixed", s.matcher, item)
		case target == nil:
			w.t.Fatalf("nagotest: %s: there is no list %q and no entry, which takes others", s.matcher, to)
		case to == item || dragContains(entry.Content, to):
			w.t.Fatalf("nagotest: %s: the entry %q cannot be moved into itself", s.matcher, item)
		case from.Id != target.Id && bool(target.Restricted) && !slices.Contains(target.Accepts, entry.Kind):
			w.t.Fatalf("nagotest: %s: the list %q does not accept the kind %q of the entry %q", s.matcher, to, entry.Kind, item)
		case before != "" && !slices.ContainsFunc(target.Items, func(it proto.DragItem) bool { return string(it.Id) == before }):
			w.t.Fatalf("nagotest: %s: the list %q has no entry %q", s.matcher, to, before)
		}

		buf, err := json.Marshal(map[string]any{
			"seq": scope.Ack + 1, "seen": scope.Ack, "item": item, "from": from.Id, "to": to, "before": before,
		})
		if err != nil {
			w.t.Fatalf("nagotest: cannot encode the move: %v", err)
		}
		return &proto.UpdateStateValueRequested{StatePointer: scope.Input, Value: proto.Str(buf), RID: w.nextRID()}
	})
	w.observe("drag-move", s.matcher.desc, start)
}

// DragOpen holds a dragged entry over the entry item, until that opens, see ui.TDragItem.OnOpen. The selection is like the
// one of [Window.DragMove]. The test fails, if there is nothing to open. The window settles afterward.
func (w *Window) DragOpen(s Selection, item string) {
	w.t.Helper()

	start := time.Now()
	w.act(s, func(s Selection) proto.NagoEvent {
		for _, list := range dragListsOf(w.dragScopeOf(s)) {
			for _, it := range list.Items {
				if string(it.Id) == item && it.Open != 0 {
					return &proto.FunctionCallRequested{Ptr: it.Open, RID: w.nextRID()}
				}
			}
		}

		w.t.Fatalf("nagotest: %s: there is no entry %q, which opens", s.matcher, item)
		return nil
	})
	w.observe("drag-open", s.matcher.desc, start)
}

// DragSend writes the raw text into the input of the scope, like the frontend writes a move of the user, see
// [proto.DragScope.Input]. Unlike [Window.DragMove], it sends exactly once and also what a user cannot do, so that a
// test can check, that the server rejects it. The window settles afterward.
func (w *Window) DragSend(scope *proto.DragScope, raw string) {
	w.t.Helper()

	start := time.Now()
	w.dispatch(&proto.UpdateStateValueRequested{StatePointer: scope.Input, Value: proto.Str(raw), RID: w.nextRID()})
	w.Settle()
	w.observe("drag-send", string(scope.Id), start)
}

// dragScopeOf returns the innermost scope, which contains the selected node.
func (w *Window) dragScopeOf(s Selection) *proto.DragScope {
	w.t.Helper()

	n := s.Node()
	if scope, ok := n.Component.(*proto.DragScope); ok {
		return scope
	}

	for _, p := range slices.Backward(n.Parents) {
		if scope, ok := p.(*proto.DragScope); ok {
			return scope
		}
	}

	w.t.Fatalf("nagotest: %s: the node is in no drag scope", s.matcher)
	return nil
}

// dragListsOf returns the lists of the scope without those of a further scope in it.
func dragListsOf(scope *proto.DragScope) []*proto.DragList {
	var lists []*proto.DragList
	walk(scope, nil, func(n Node) bool {
		list, ok := n.Component.(*proto.DragList)
		if !ok {
			return true
		}

		for _, p := range slices.Backward(n.Parents) {
			if inner, ok := p.(*proto.DragScope); ok {
				if inner == scope {
					lists = append(lists, list)
				}
				break
			}
		}
		return true
	})

	return lists
}

// dragContains tells, whether the content of an entry contains the list or the entry with the id.
func dragContains(content proto.Component, id string) bool {
	found := false
	walk(content, nil, func(n Node) bool {
		if list, ok := n.Component.(*proto.DragList); ok {
			found = found || string(list.Id) == id || slices.ContainsFunc(list.Items, func(it proto.DragItem) bool { return string(it.Id) == id })
		}
		return !found
	})

	return found
}
