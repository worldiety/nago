// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package treeview

import (
	"errors"
	"fmt"
	"slices"

	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
)

type Node[T any, ID comparable] struct {
	ID                 ID
	Icon               core.SVG
	Expandable         bool
	Label              string
	AccessibilityLabel string
	Children           []*Node[T, ID]
	Data               T
}

func (n *Node[T, ID]) Walk(visit func(node *Node[T, ID]) bool) bool {
	if n == nil {
		return false
	}

	if !visit(n) {
		return false
	}

	for _, child := range n.Children {
		if !child.Walk(visit) {
			return false
		}
	}

	return true
}

// The TreeStateModel separates the expanded and selected state of the entire tree from the actual nodes.
// This makes it easy to refresh the tree in each rendering but keeps the expanded and selected states alive.
type TreeStateModel[ID comparable] struct {
	Expanded map[ID]bool
	Selected map[ID]bool
}

func (t *TreeStateModel[ID]) init() {
	if t.Expanded == nil {
		t.Expanded = map[ID]bool{}
	}

	if t.Selected == nil {
		t.Selected = map[ID]bool{}
	}
}

func (t TreeStateModel[ID]) FirstSelected() (ID, bool) {
	for k, v := range t.Selected {
		if v {
			return k, true
		}
	}

	var zero ID
	return zero, false
}

// Move is a move of a node by the user, see [TTreeView.OnMove].
type Move[T any, ID comparable] struct {
	Node *Node[T, ID]
	// From contains the node, and To shall contain it. At the top, that is the root.
	From, To *Node[T, ID]
	// Before is the child of To, before which the node shall stand, or nil for the end.
	Before *Node[T, ID]
}

// Apply moves the node from the children of From to those of To.
func (m Move[T, ID]) Apply() {
	is := func(node *Node[T, ID]) func(*Node[T, ID]) bool {
		return func(n *Node[T, ID]) bool { return n == node }
	}

	m.From.Children = slices.DeleteFunc(slices.Clone(m.From.Children), is(m.Node))
	at := len(m.To.Children)
	if i := slices.IndexFunc(m.To.Children, is(m.Before)); m.Before != nil && i >= 0 {
		at = i
	}
	m.To.Children = slices.Insert(slices.Clone(m.To.Children), at, m.Node)
}

type TTreeView[T any, ID comparable] struct {
	root        *Node[T, ID]
	indentDP    float64
	action      func(*Node[T, ID])
	onMove      func(Move[T, ID]) error
	frame       ui.Frame
	state       *core.State[TreeStateModel[ID]]
	multiselect bool
}

func TreeView[T any, ID comparable](root *Node[T, ID], state *core.State[TreeStateModel[ID]]) TTreeView[T, ID] {
	return TTreeView[T, ID]{root: root, indentDP: 16, frame: ui.Frame{}.FullWidth(), state: state}
}

func (c TTreeView[T, ID]) Frame(frame ui.Frame) TTreeView[T, ID] {
	c.frame = frame
	return c
}

func (c TTreeView[T, ID]) Multiselect(multiselect bool) TTreeView[T, ID] {
	c.multiselect = multiselect
	return c
}

// Expand expands or collapses the node and all its children recursively.
func (c TTreeView[T, ID]) Expand(id ID, expanded bool) {
	var root *Node[T, ID]
	c.root.Walk(func(n *Node[T, ID]) bool {
		if n.ID == id {
			root = n
			return false
		}

		return true
	})

	state := c.state.Get()
	state.init()

	if root != nil {
		c.root.Walk(func(node *Node[T, ID]) bool {
			state.Expanded[node.ID] = expanded
			return true
		})
	}

	c.state.Set(state)
	c.state.Notify()
	c.state.Invalidate()
}

// Select selects the node and all its children recursively.
func (c TTreeView[T, ID]) Select(id ID, selected bool) {
	var root *Node[T, ID]
	c.root.Walk(func(n *Node[T, ID]) bool {
		if n.ID == id {
			root = n
			return false
		}

		return true
	})

	state := c.state.Get()
	state.init()

	if root != nil {
		c.root.Walk(func(node *Node[T, ID]) bool {
			state.Selected[node.ID] = selected
			return true
		})
	}

	c.state.Set(state)
	c.state.Notify()
	c.state.Invalidate()
}

func (c TTreeView[T, ID]) Render(ctx core.RenderContext) core.RenderNode {
	if c.root == nil {
		return ui.VStack().Render(ctx)
	}

	if c.onMove != nil {
		return c.renderMovable(ctx)
	}

	var tmp []core.View
	for _, child := range c.root.Children {
		tmp = append(tmp, c.renderNode(child, 0, nil)...)
	}

	return ui.VStack(
		tmp...,
	).Render(ctx)
}

func (c TTreeView[T, ID]) Action(fn func(*Node[T, ID])) TTreeView[T, ID] {
	c.action = fn
	return c
}

// OnMove lets the user drag the nodes by their grips: before or behind another one, or into one, which is Expandable or
// has children. Holding a node over a collapsed one expands it. Like with [ui.TDragScope.OnMove], the function must have
// applied the move, when it returns, e.g. by [Move.Apply], if the nodes outlive a rendering. An error is shown in the
// tree, and the node jumps back. A node never goes into itself or one of its descendants.
//
// The nodes are identified by the text of their ID as of [fmt.Sprint], which must be unique within the tree.
func (c TTreeView[T, ID]) OnMove(fn func(m Move[T, ID]) error) TTreeView[T, ID] {
	c.onMove = fn
	return c
}

// rootList is the id of the list with the nodes at the top. The root itself is not shown and may have no ID.
const rootList = "nago.treeview.root"

func (c TTreeView[T, ID]) renderMovable(ctx core.RenderContext) core.RenderNode {
	nodes := map[string]*Node[T, ID]{rootList: c.root}
	for _, child := range c.root.Children {
		child.Walk(func(node *Node[T, ID]) bool {
			nodes[dragID(node)] = node
			return true
		})
	}

	return ui.DragScope("nago.treeview."+c.state.ID(), c.renderList(rootList, c.root).Frame(c.frame)).
		OnMove(func(m ui.DragMove) error {
			move := Move[T, ID]{Node: nodes[m.Item], From: nodes[m.From], To: nodes[m.To], Before: nodes[m.Before]}
			if move.Node == nil || move.From == nil || move.To == nil {
				return errors.New(ui.StrDragOutdated.Get(ctx.Window()))
			}
			return c.onMove(move)
		}).
		Render(ctx)
}

func dragID[T any, ID comparable](n *Node[T, ID]) string {
	return fmt.Sprint(n.ID)
}

func (c TTreeView[T, ID]) renderList(id string, parent *Node[T, ID]) ui.TDragList {
	return ui.DragList(id, ui.ForEach(parent.Children, func(n *Node[T, ID]) ui.TDragItem {
		row := ui.HStack(ui.DragHandle(), c.renderRow(n, 0, ui.Frame{}.FullWidth())).FullWidth()
		expanded := c.state.Get().Expanded[n.ID]

		var content core.View = row
		if expanded && len(n.Children) > 0 {
			content = ui.VStack(
				row,
				ui.VStack(c.renderList(dragID(n), n)).FullWidth().Padding(ui.Padding{Left: ui.L(c.indentDP)}),
			).FullWidth()
		}

		item := ui.DragItem(dragID(n), content).Label(n.Label).DropInto(n.Expandable)
		if n.Expandable && !expanded {
			item = item.OnOpen(func() { c.expand(n.ID) })
		}
		return item
	})...).Label(parent.Label)
}

// expand shows the children of the node.
func (c TTreeView[T, ID]) expand(id ID) {
	state := c.state.Get()
	state.init()
	state.Expanded[id] = true
	c.state.Set(state)
	c.state.Notify()
	c.state.Invalidate()
}

func (c TTreeView[T, ID]) renderNode(n *Node[T, ID], indent int, dst []core.View) []core.View {
	dst = append(dst, c.renderRow(n, indent, c.frame))
	if c.state.Get().Expanded[n.ID] {
		for _, child := range n.Children {
			dst = c.renderNode(child, indent+1, dst)
		}
	}

	return dst
}

func (c TTreeView[T, ID]) renderRow(n *Node[T, ID], indent int, frame ui.Frame) core.View {
	var ico core.SVG

	n.Expandable = n.Expandable || len(n.Children) > 0

	nExpanded := c.state.Get().Expanded[n.ID]
	nSelected := c.state.Get().Selected[n.ID]

	if n.Expandable && !nExpanded {
		ico = icons.ChevronRight
	} else if n.Expandable {
		ico = icons.ChevronDown
	}

	var bgColor ui.Color
	if nSelected {
		bgColor = ui.ColorInteractive
	}

	return ui.HStack(
		ui.If(len(ico) == 0, ui.Space(ui.L24)),
		ui.If(len(ico) != 0, ui.ImageIcon(ico)),
		ui.If(len(n.Icon) != 0, ui.ImageIcon(n.Icon)),
		ui.Text(n.Label),
	).
		Alignment(ui.Leading).
		Action(func() {
			state := c.state.Get()
			state.init()

			if !c.multiselect {
				for k := range state.Selected {
					state.Selected[k] = false
				}
			}

			state.Selected[n.ID] = true
			state.Expanded[n.ID] = !state.Expanded[n.ID]
			c.state.Set(state)

			if c.action != nil {
				c.action(n)
			}

			c.state.Notify()
			c.state.Invalidate()
		}).
		BackgroundColor(bgColor).
		Padding(ui.Padding{Left: ui.L(float64(indent) * c.indentDP), Top: ui.L4, Bottom: ui.L4, Right: ui.L4}).
		Border(ui.Border{}.Radius(ui.L4)).
		Frame(frame).
		AccessibilityLabel(n.AccessibilityLabel)
}
