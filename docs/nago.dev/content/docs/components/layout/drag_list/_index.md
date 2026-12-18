---
title: Drag List
---

A drag list is a column of entries which the user sorts by dragging. Connect several lists with a `DragScope` to move
entries between them, e.g. for a Kanban board. There are no drop areas to plan for: every point of a list is a place to
drop, and the entries make space where the dragged one will stand.

![Drag List](drag-list.webp)

```go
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
```

The user moves an entry

- with the mouse from any point of it, except in an enabled text field, a slider and the like,
- with a finger at the grip at once, or elsewhere after holding it for half a second, so that a swipe still scrolls,
- with the keyboard at the grip: `Alt` and an arrow key move it, `Enter` applies and `Escape` cancels,
- with the menu which a click on the grip opens.

A scroll view scrolls while the pointer is close to its edge. `Escape` cancels the drag. A screen reader announces
each step.

## Moves

`OnMove` gets a `DragMove` with the id of the entry, the lists it comes from and goes to, and the id of the entry
before which it shall stand. `Before` is empty at the end of the list. Because the move names a neighbour instead of an
index, it stays right if somebody else inserts an entry in the meantime. `ApplyDragMove` applies it to a slice.

The client shows the entry at its new place at once. Apply the move before `OnMove` returns, otherwise the entry jumps
back. An error is shown below the list until the next move. The list does not trust the client: it passes on a move only
if it is valid for the last render, so a fixed entry, or a kind which the list does not accept, never reaches your code.

## Boards

Wrap the lists in a `DragScope` and set `OnMove` there. The scope does not affect the layout, so the lists can be
anywhere in its content, also within an entry of another list. Ids of lists and entries must be unique within the scope.

![Board with a Drag Scope](drag-scope.webp)

```go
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
```

A short or empty column needs no height of its own: while the user drags, the space below a list belongs to it, down to
the end of the longest one. Give each list a `Label`, because the menu offers the other lists by name.

## Appearance

The list only defines the behavior. The content of an entry is any view, and so is everything around the lists.

- `DragHandle()` places the grip within the content, e.g. at the end of a card. Without it, the grip stands before the
  content. `DragHandle().Content(view)` replaces its dots.
- `Slot(view)` fills the free place, which has a dashed border by default.
- `Empty(view)` is shown while the list has no entry.
- `Gap` and `Frame` set the space between the entries and the size of the list.

The entries always stand one below the other. For views which the user drops onto each other instead of between others,
e.g. a file onto a folder, use the [Drag and Drop Area](../dnd/).

## Constructors

| Constructor | Description |
|-------------|-------------|
| `func DragHandle() TDragHandle` | Places the grip within the content of an entry. |
| `func DragItem(id string, content core.View) TDragItem` | Creates an entry of a list. |
| `func DragList(id string, items ...TDragItem) TDragList` | Creates a list with the full width. |
| `func DragScope(id string, content core.View) TDragScope` | Connects all lists within the content. |

## Functions

| Function | Description |
|----------|-------------|
| `func ApplyDragMove[T any](items []T, id func(T) string, m DragMove) []T` | Returns the items in their order after the move. |

## Methods

| Method | Description |
|--------|-------------|
| `TDragHandle.Content(view core.View) TDragHandle` | Replaces the dots of the grip. |
| `TDragItem.Fixed(fixed bool) TDragItem` | Keeps the entry from being moved. Others can still be moved before and behind it. |
| `TDragItem.Kind(kind string) TDragItem` | Sets the kind of the entry for `Accepts`. |
| `TDragItem.Label(label string) TDragItem` | Sets the name for the menu and a screen reader, by default the text of the content. |
| `TDragList.Accepts(kinds ...string) TDragList` | Limits the entries from other lists to those with one of the kinds. |
| `TDragList.Append(items ...TDragItem) TDragList` | Appends entries. |
| `TDragList.Empty(view core.View) TDragList` | Sets the view of a list without entries. |
| `TDragList.Frame(frame Frame) TDragList` | Sets the size of the list. |
| `TDragList.Gap(gap Length) TDragList` | Sets the space between the entries. |
| `TDragList.Label(label string) TDragList` | Sets the name of the list for the menu and a screen reader. |
| `TDragList.OnMove(fn func(m DragMove) error) TDragList` | Is invoked with each move in a list on its own, which needs no scope. |
| `TDragList.Slot(view core.View) TDragList` | Sets the view of the free place. |
| `TDragScope.OnMove(fn func(m DragMove) error) TDragScope` | Is invoked with each move in or between the lists of the scope. |

## Related

- [Drag and Drop Area](../dnd/), [VStack](../vstack/), [ScrollView](../scroll_view/)
- Tutorials: [Kanban board](/docs/examples/tutorial-125-kanban/)
