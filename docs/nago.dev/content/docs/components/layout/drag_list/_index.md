---
title: Drag List
---

A drag list contains entries which the user sorts by dragging: in a column, a row or a grid. Connect several lists with
a `DragScope` to move entries between them, e.g. for a Kanban board. An entry can also take others, like a folder. There
are no drop areas to plan for: every point of a list is a place to drop, and the entries make space where the dragged one
will stand.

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

## Layouts

`Layout` sets how the list arranges its entries. The server and your code work the same in each of them.

| Layout | Entries |
|--------|---------|
| `DragColumn()` | One below the other, each with the width of the list. This is the default. |
| `DragRow()` | Side by side in a single row, each with its own width, e.g. the columns of a board. Put the list into a horizontal `ScrollView` if they may not fit. |
| `DragWrap()` | Side by side, each with its own size, continued in the next row, e.g. tags. |
| `DragGrid(columns)` | In a grid with a fixed number of columns. |
| `DragTiles(minWidth)` | In a grid with as many columns as fit, e.g. four on a desktop and two on a phone. |

![Drag List with the layout DragTiles](drag-tiles.webp)

```go
photos := core.AutoState[[]string](wnd).Init(func() []string {
	return []string{"Lighthouse", "Harbor", "Dunes", "Ferry", "Market", "Bridge", "Garden"}
})

return DragList("photos", ForEach(photos.Get(), func(photo string) TDragItem {
	return DragItem(photo, HStack(DragHandle(), Text(photo)).
		BackgroundColor(ColorCardBody).
		Border(Border{}.Radius(L8)).
		Frame(Frame{Width: Full, Height: L80}),
	)
})...).
	Layout(DragTiles(L144)).
	Gap(L12).
	Frame(Frame{Width: L560}).
	OnMove(func(m DragMove) error {
		photos.Set(ApplyDragMove(photos.Get(), func(photo string) string { return photo }, m))
		return nil
	})
```

The entries of a row of a grid have the same height. Give the content the height `Full`, so that all cards fill it.

## Folders

With `DropInto`, an entry takes others. Dropped onto its middle, an entry goes into it, and dropped at its edges, it goes
before or behind it. `To` of the move is then the id of the entry, and `Before` is empty. `Accepts` limits the kinds,
like the one of a list.

![Drag List with folders](drag-into.webp)

```go
list := DragList("desk").Gap(L4).Frame(Frame{Width: L400})
for _, f := range files.Get() {
	if f.folder != "" {
		continue
	}
	icon, label := icons.DocumentText, f.name
	if f.isDir {
		icon = icons.Folder
		label = fmt.Sprintf("%s (%d)", f.name, countIf(files.Get(), func(o file) bool { return o.folder == f.name }))
	}
	row := HStack(ImageIcon(icon), Text(label)).Gap(L8).Alignment(Leading).FullWidth()
	list = list.Append(DragItem(f.name, row).DropInto(f.isDir))
}

return list.OnMove(func(m DragMove) error {
	moved := ApplyDragMove(files.Get(), func(f file) string { return f.name }, m)
	for i := range moved {
		if moved[i].name == m.Item && m.To != "desk" {
			moved[i].folder = m.To
		}
	}
	files.Set(moved)
	return nil
})
```

To show what is in an open folder, put a `DragList` with the same id into the content of the entry. `To` is then the same
whether the folder is open or closed, and the user can drop between the entries in it. `OnOpen` is invoked when the user
holds an entry over a closed folder for about a second. An entry never goes into itself or into a folder within it. For a
tree of labels and icons, the [Tree View](../../composite/tree_view/) does all of this.

So that a folder does not run away from the pointer, the entries of a list with folders only make space after the pointer
has come to rest.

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

To let the user sort the columns as well, make them the entries of a list with the layout `DragRow`. Set different kinds
for columns and cards and limit each list with `Accepts`, so that a column does not end up between the cards.

## Appearance

The list only defines the behavior. The content of an entry is any view, and so is everything around the lists.

- `DragHandle()` places the grip within the content, e.g. at the end of a card. Without it, the grip stands before the
  content. `DragHandle().Content(view)` replaces its dots.
- `Slot(view)` fills the free place, which has a dashed border by default.
- `Empty(view)` is shown while the list has no entry.
- `Gap` and `Frame` set the space between the entries and the size of the list.

For views which the user drops onto each other without any list, use the [Drag and Drop Area](../dnd/).

## Constructors

| Constructor | Description |
|-------------|-------------|
| `func DragColumn() DragLayout` | Arranges the entries one below the other. |
| `func DragGrid(columns int) DragLayout` | Arranges the entries in a grid with a fixed number of columns. |
| `func DragHandle() TDragHandle` | Places the grip within the content of an entry. |
| `func DragItem(id string, content core.View) TDragItem` | Creates an entry of a list. |
| `func DragList(id string, items ...TDragItem) TDragList` | Creates a list with the full width. |
| `func DragRow() DragLayout` | Arranges the entries side by side in a single row. |
| `func DragScope(id string, content core.View) TDragScope` | Connects all lists within the content. |
| `func DragTiles(minWidth Length) DragLayout` | Arranges the entries in a grid with as many columns as fit. |
| `func DragWrap() DragLayout` | Arranges the entries side by side and continues in the next row. |

## Functions

| Function | Description |
|----------|-------------|
| `func ApplyDragMove[T any](items []T, id func(T) string, m DragMove) []T` | Returns the items in their order after the move. |

## Methods

| Method | Description |
|--------|-------------|
| `TDragHandle.Content(view core.View) TDragHandle` | Replaces the dots of the grip. |
| `TDragItem.Accepts(kinds ...string) TDragItem` | Limits the entries which can be dropped into this one to those with one of the kinds. |
| `TDragItem.DropInto(into bool) TDragItem` | Lets the user drop other entries into this one. |
| `TDragItem.Fixed(fixed bool) TDragItem` | Keeps the entry from being moved. Others can still be moved before and behind it. |
| `TDragItem.Kind(kind string) TDragItem` | Sets the kind of the entry for `Accepts`. |
| `TDragItem.Label(label string) TDragItem` | Sets the name for the menu and a screen reader, by default the text of the content. |
| `TDragItem.OnOpen(fn func()) TDragItem` | Is invoked when the user holds an entry over this one, e.g. to expand a folder. |
| `TDragList.Accepts(kinds ...string) TDragList` | Limits the entries from other lists to those with one of the kinds. |
| `TDragList.Append(items ...TDragItem) TDragList` | Appends entries. |
| `TDragList.Empty(view core.View) TDragList` | Sets the view of a list without entries. |
| `TDragList.Frame(frame Frame) TDragList` | Sets the size of the list. |
| `TDragList.Gap(gap Length) TDragList` | Sets the space between the entries. |
| `TDragList.Label(label string) TDragList` | Sets the name of the list for the menu and a screen reader. |
| `TDragList.Layout(layout DragLayout) TDragList` | Sets how the entries are arranged. |
| `TDragList.OnMove(fn func(m DragMove) error) TDragList` | Is invoked with each move in a list on its own, which needs no scope. |
| `TDragList.Slot(view core.View) TDragList` | Sets the view of the free place. |
| `TDragScope.OnMove(fn func(m DragMove) error) TDragScope` | Is invoked with each move in or between the lists of the scope. |

## Related

- [Drag and Drop Area](../dnd/), [Tree View](../../composite/tree_view/), [ScrollView](../scroll_view/)
- Tutorials: [Kanban board](/docs/examples/tutorial-125-kanban/), [File manager](/docs/examples/tutorial-126-file-manager/)
