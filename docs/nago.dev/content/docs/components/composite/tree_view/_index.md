---
title: Tree View
---

The tree view shows hierarchical data, e.g. folders or categories, with expandable nodes. The root node
itself is not shown. The expanded and selected nodes live in a separate `TreeStateModel`, so you can
rebuild the nodes on each render without losing that state.

![Tree View](tree_view.webp)

```go
func view(wnd core.Window) core.View {
    type file = treeview.Node[string, string]

    root := &file{ID: "root", Label: "project", Icon: icons.Folder, Expandable: true, Children: []*file{
        {ID: "cmd", Label: "cmd", Icon: icons.Folder, Expandable: true, Children: []*file{
            {ID: "main.go", Label: "main.go", Icon: icons.DocumentText},
        }},
        {ID: "internal", Label: "internal", Icon: icons.Folder, Expandable: true, Children: []*file{
            {ID: "orders.go", Label: "orders.go", Icon: icons.DocumentText},
            {ID: "customers.go", Label: "customers.go", Icon: icons.DocumentText},
        }},
        {ID: "go.mod", Label: "go.mod", Icon: icons.DocumentText},
    }}

    state := core.AutoState[treeview.TreeStateModel[string]](wnd).Init(func() treeview.TreeStateModel[string] {
        return treeview.TreeStateModel[string]{
            Expanded: map[string]bool{"root": true, "internal": true},
            Selected: map[string]bool{"orders.go": true},
        }
    })

    return treeview.TreeView(root, state).
        Action(func(n *file) {
            // open the file n.ID
        }).
        Frame(Frame{Width: L320})
}
```

## Moving Nodes

With `OnMove`, the user drags the nodes by their grips: between two others, or into a node which is `Expandable` or has
children. Holding a node over a collapsed one expands it. The keyboard and the menu of the grip work like in a
[Drag List](../../layout/drag_list/).

![Tree View with nodes which the user moves](tree_view_move.webp)

```go
// the nodes must outlive a rendering, so that Apply can change them
root := core.AutoState[*file](wnd).Init(func() *file { return loadFiles() })

return treeview.TreeView(root.Get(), state).
    OnMove(func(m treeview.Move[string, string]) error {
        if m.To.ID == "cmd" && m.Node.Expandable {
            return errors.New("The folder cmd only contains files.")
        }
        m.Apply()
        return nil
    })
```

The `Move` contains the `Node`, its parents `From` and `To`, and the child `Before` which it shall stand, or nil for the
end. At the top, the parent is the root. `Apply` changes the `Children` of the parents. If you build the nodes from your
own data on each render, change that data instead. An error is shown in the tree, and the node jumps back. The IDs must be
unique within the tree, also as text.

## Constructors

```go
func TreeView[T any, ID comparable](root *Node[T, ID], state *core.State[TreeStateModel[ID]]) TTreeView[T, ID]
```

TreeView creates a tree view for the given root node. The state holds which nodes are expanded and selected.

## Methods

| Method | Description |
|--------|-------------|
| `Action(fn func(*Node[T, ID])) TTreeView[T, ID]` | Action sets the callback which is invoked when a node is clicked. |
| `Expand(id ID, expanded bool)` | Expand expands or collapses the node and all its children recursively. |
| `Frame(frame ui.Frame) TTreeView[T, ID]` | Frame sets the layout frame. |
| `Multiselect(multiselect bool) TTreeView[T, ID]` | Multiselect allows more than one selected node. |
| `OnMove(fn func(m Move[T, ID]) error) TTreeView[T, ID]` | OnMove lets the user move the nodes by dragging. |
| `Select(id ID, selected bool)` | Select selects the node and all its children recursively. |

## Related

- [Drag List](../../layout/drag_list/)
- [List](../list/)
- [Flow Chart](../flow_chart/)
