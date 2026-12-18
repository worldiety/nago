---
title: Drag and Drop Area
linkTitle: DnD Area
---

A drag and drop area wraps views which the user can drag, or onto which the user can drop other areas. Give
every area an `ID`. A drop target lists the IDs it accepts with `Droppable`; when one of them is dropped, its ID
is written into the state bound with `InputValue`. Moving the dropped view is up to you: change your model in
an `Observe` of that state and render again. To sort entries or to move them between columns, use a
[Drag List](../drag_list/) instead, which needs no areas between the entries.

The user drags with the mouse, or with a finger after holding it still for half a second. `Escape` cancels the drag,
and a scroll view scrolls, while the pointer is close to its edge. Areas can be nested: the innermost one which
accepts the dragged ID gets it, e.g. a folder within a column. An enabled text field, a slider, a sheet or a week calendar
within a draggable area keeps the pointer for itself, so the user drags the area next to it.

![Drag and Drop Area](dnd.webp)

```go
dropped := core.AutoState[string](wnd).Observe(func(id string) {
	// the area with this id was dropped onto the zone
})

item := func(id, label string) core.View {
	return DnDArea(
		VStack(Text(label)).BackgroundColor("#C9E7F8").Frame(Frame{}.Size(L80, L80)),
	).ID(id).CanDrag(true)
}

return HStack(
	VStack(item("a", "A"), item("b", "B")).Gap(L16),
	DnDArea(
		VStack(Text("Drop A here")).BackgroundColor("#FDE2C4").Frame(Frame{}.Size(L200, L200)),
	).ID("zone").
		CanDrop(true).
		Droppable("a").
		InputValue(dropped),
).Gap(L32)
```

## Constructors

| Constructor | Description |
|-------------|-------------|
| `func DnDArea(children ...core.View) TDnDArea` | Creates an area which contains the given views. |

## Methods

| Method | Description |
|--------|-------------|
| `CanDrag(canDrag bool) TDnDArea` | Allows the user to drag the area. |
| `CanDrop(canDrop bool) TDnDArea` | Allows the user to drop other areas onto this area. |
| `Droppable(ids ...string) TDnDArea` | Sets the IDs of the areas which may be dropped onto this area. |
| `Frame(frame Frame) TDnDArea` | Sets the frame of the area. |
| `ID(id string) TDnDArea` | Sets the ID which identifies the area when it is dropped. |
| `InputValue(state *core.State[string]) TDnDArea` | Binds a state which receives the ID of the area dropped onto this area. |

## Related

- [Drag List](../drag_list/), [VStack](../vstack/), [Box](../box/)
- Tutorials: [Drag and drop](/docs/examples/tutorial-80-drag-and-drop/)
