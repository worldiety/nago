---
title: Sheet
---

A sheet is a spreadsheet like table for large data, e.g. a planning table with tens of thousands of rows. It has
frozen rows and columns, styled and merged cells, the keyboard navigation of a spreadsheet application and ranges,
which the user selects and copies, e.g. into Excel. It lives in package `presentation/ui/sheet`. The sheet does not
keep your data: you pass a function, which returns a cell on demand, and Nago calls it only for the cells around the
visible area. So a large sheet renders as fast as a small one. An edit is an event, which you handle with your own
use cases in `OnEdit`. For a small list of records, use a [Table](../../composite/table/) or a
[Data View](../../composite/data_view/) instead.

![Sheet](sheet.webp)

```go
type product struct {
	Name     string
	Category string
	Stock    int
	Price    float64
}

var categories = []string{"Hardware", "Software", "Service"}

func view(wnd core.Window) core.View {
	products := core.AutoState[[]product](wnd).Init(func() []product {
		list := make([]product, 10_000)
		for i := range list {
			list[i] = product{Name: fmt.Sprintf("Product %d", i+1), Category: categories[i%3], Stock: i % 40, Price: float64(i%97)*1.25 + 3}
		}
		return list
	})

	header := []string{"Product", "Category", "Stock", "Price", "Value"}
	valueStyle := sheet.Style{Bold: true, BackgroundColor: "#fff4e0"}
	cell := func(row, col int) sheet.Cell {
		if row == 0 {
			return sheet.Cell{Text: header[col], Style: sheet.Style{Bold: true}}
		}

		p := products.Get()[row-1]
		switch col {
		case 0:
			return sheet.Cell{Text: p.Name, Editor: sheet.EditorText}
		case 1:
			return sheet.Cell{Text: p.Category, Editor: sheet.EditorSelect, Options: categories}
		case 2:
			v := strconv.Itoa(p.Stock)
			return sheet.Cell{Text: v, Value: v, Type: sheet.ValueNumber, Editor: sheet.EditorNumber}
		case 3:
			return money(p.Price, sheet.Style{})
		default:
			return money(float64(p.Stock)*p.Price, valueStyle)
		}
	}

	return sheet.Sheet("products", len(products.Get())+1, len(header), cell).
		Frozen(1, 1).
		ColumnWidths(map[int]float64{0: 160, 1: 120}).
		OnEdit(func(e sheet.Edit) error {
			list := slices.Clone(products.Get())
			p := &list[e.Row-1]
			switch e.Col {
			case 0:
				p.Name = e.Value
			case 1:
				p.Category = e.Value
			case 2:
				n, err := strconv.Atoi(e.Value)
				if err != nil || n < 0 {
					return std.NewLocalizedError("Invalid stock", "Enter a whole number of 0 or more.")
				}
				p.Stock = n
			}
			products.Set(list)
			return nil
		}).
		Frame(Frame{Width: Full, Height: L320})
}

// money returns a read-only cell with an amount, which is copied as a number.
func money(v float64, style sheet.Style) sheet.Cell {
	return sheet.Cell{
		Text:  fmt.Sprintf("%.2f €", v),
		Value: strconv.FormatFloat(v, 'f', 2, 64),
		Type:  sheet.ValueNumber,
		Style: style,
	}
}
```

The example keeps the rows in a state for brevity. In an application, the cell function reads from your use cases
and must be fast, because it runs for every rendered cell. Row 0 is the header here, so the example subtracts 1
from the row index.

A `sheet.Cell` has a `Text`, which the sheet shows, and a `Value`, which is copied, e.g. `1234.5` for the text
`1.234,50 €`. Its `Type` (`ValueText`, `ValueNumber`, `ValueBool`, `ValueDate`) sets the default alignment and how
the value is copied. Its `Editor` (`EditorNone`, `EditorText`, `EditorNumber`, `EditorSelect` with `Options`,
`EditorCheckbox`) lets the user change the cell. A `View` shows any view instead of the text, e.g. a link with an
action; it costs more than a text, so use it for a few columns only. A `sheet.Style` sets colors, bold, italic,
underline, the alignment, the wrapping of long text, borders, the padding and the font size; equal styles are sent
once.

`OnEdit` receives a `sheet.Edit` with row, column and the entered value. Return a `std.LocalizedError` to show its
description at the cell. Any other error is logged and the cell shows a generic message. After an edit, the sheet
renders again and shows whatever the cell function returns.

Sorting and filtering are use cases of your application as well: `OnSort` and `OnFilter` offer them in the header,
i.e. in the last frozen row, and you pass the result back with `Sorted` and `Filtered`. The user may change the width
of columns and hide rows and columns, see `Customizable`; bind a `*core.State[sheet.Layout]` with `Layout` to store
these changes. If a render leaves the sheet out for a moment, e.g. while an error replaces it, call
`sheet.KeepStates(wnd, id)` so that the sheet finds its scroll position and layout again afterward.

Each change of the visible area, e.g. while the user scrolls, renders the whole page again. On a page with few other
views, scrolling is fluent; many other views slow it down, so give a large sheet a page of its own.

## Constructors

| Constructor | Description |
|---|---|
| `func Sheet(id string, rows, cols int, cell func(row, col int) Cell) TSheet` | Creates a sheet of the given size. The id must be unique within the window. |

## Functions

| Function | Description |
|---|---|
| `func KeepStates(wnd core.Window, id string)` | KeepStates keeps the states of the sheet with the id in a render, which does not render the sheet, e.g. while an error tile stands in its place, so that the sheet finds them again afterward, with the same pointers, e.g. the window the user looks at and its layout. |
| `func All(line Line) Borders` | All returns borders with the same line at every side. |

## Methods

| Method | Description |
|---|---|
| `AllowPaste(allow bool) TSheet` | AllowPaste lets the user paste values, e.g. copied from Excel, into the cells, starting at the active one. |
| `ColumnWidth(width float64) TSheet` | ColumnWidth sets the default width of the columns in dp, 100 by default. |
| `ColumnWidths(widths map[int]float64) TSheet` | ColumnWidths sets the width of single columns in dp, by their index. |
| `Customizable(customizable bool) TSheet` | Customizable lets the user change the width of the columns by dragging the edge of a header cell, i.e. a cell of a frozen row, and hide rows and columns by the context menu. |
| `Density(density Density) TSheet` | Density defines the height of the rows and the padding of the cells. |
| `Disabled(disabled bool) TSheet` | Disabled shows the sheet without editors. |
| `FilterableColumns(cols ...int) TSheet` | FilterableColumns restricts filtering to the given columns. |
| `Filtered(filters map[int]string) TSheet` | Filtered shows the filters of the application by their column in the header, see `OnFilter`. |
| `Frame(frame ui.Frame) TSheet` | Frame sets the size of the sheet. |
| `Frozen(rows, cols int) TSheet` | Frozen keeps the given number of leading rows and columns visible while scrolling, e.g. a header row. |
| `GridColor(color ui.Color) TSheet` | GridColor sets the color of the grid lines. |
| `HiddenCols(cols ...int) TSheet` | HiddenCols hides the columns with the given indices. |
| `HiddenRows(rows ...int) TSheet` | HiddenRows hides the rows with the given indices. |
| `Layout(state *core.State[Layout]) TSheet` | Layout binds the state, which keeps the changes of the user to the layout, e.g. to store them in the settings of the user. |
| `Merges(merges ...Merge) TSheet` | Merges joins rectangles of cells, see `Merge`. |
| `OnEdit(fn func(Edit) error) TSheet` | OnEdit is invoked with every edit of a cell with an Editor. |
| `OnFilter(fn func(col int, text string)) TSheet` | OnFilter offers a text filter in the header, i.e. in the last frozen row, see `Frozen`. |
| `OnSort(fn func(Sorting)) TSheet` | OnSort offers sorting in the header, i.e. in the last frozen row, see `Frozen`. |
| `RowHeights(heights map[int]float64) TSheet` | RowHeights sets the height of single rows in dp, by their index. |
| `SortableColumns(cols ...int) TSheet` | SortableColumns restricts sorting to the given columns. |
| `Sorted(sorting Sorting) TSheet` | Sorted shows the sorting of the application in the header, see `OnSort`. |
| `Visible(visible bool) TSheet` | Visible shows or hides the sheet. |

## Related

- [Table](../../composite/table/) and [Data View](../../composite/data_view/) for smaller lists of records
- Tutorials: [Sheet](/docs/examples/tutorial-116-sheet/)
