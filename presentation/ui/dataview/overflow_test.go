// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package dataview_test

import (
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui/dataview"
	"go.wdy.de/nago/presentation/ui/pager"
)

func configureOverflow(cfg *application.Configurator) {
	cfg.SetApplicationID("de.worldiety.dataview")

	cfg.RootView("overflow", func(wnd core.Window) core.View {
		return peopleView(wnd).Style(dataview.Table).ModelOptions(pager.ModelOptions{PageSize: 3})
	})

	cfg.RootView("overflow-wide", func(wnd core.Window) core.View {
		return peopleView(wnd).Style(dataview.Table).ModelOptions(pager.ModelOptions{PageSize: 3}).
			TableOptions(dataview.TableOptions{MinWidth: "1800px"})
	})
}

// TestTableScrollsWithinTheView: without a minimum width, the table is placed like a table of markdown, in a scroll
// view with both axes within a grid of a single column, thus the cells wrap their texts first and only a table, which
// does not fit even then, scrolls within the width of the view. With a minimum width, the table scrolls horizontally
// only. In both cases, only the table scrolls: the action bar above and the footer with the entries, the page and the
// pager stay outside of the scroll view, and the footer is no row of the table.
func TestTableScrollsWithinTheView(t *testing.T) {
	for _, tc := range []struct {
		route core.NavigationPath
		axis  proto.ScrollViewAxis
		grid  bool // the scroll view is within a grid of a single column
	}{
		{"overflow", proto.ScrollViewAxisBoth, true},
		{"overflow-wide", proto.ScrollViewAxisHorizontal, false},
	} {
		t.Run(string(tc.route), func(t *testing.T) {
			app := nagotest.New(t, configureOverflow)
			w := app.Open(t, nil, tc.route, nagotest.Locale("en"), nagotest.Size(1440, 900))

			scroll := w.Find(nagotest.And(nagotest.Type[*proto.ScrollView](), nagotest.Containing(nagotest.Type[*proto.Table]())))
			if got := scroll.Node().Component.(*proto.ScrollView).Axis; got != tc.axis {
				t.Errorf("unexpected axis %v, want %v", got, tc.axis)
			}

			if tc.grid {
				var grid *proto.Grid
				parents := scroll.Node().Parents
				for i := len(parents) - 1; i >= 0 && grid == nil; i-- {
					grid, _ = parents[i].(*proto.Grid)
				}

				if grid == nil {
					t.Errorf("the scroll view is not within a grid, thus the table widens everything around it")
				} else if grid.Columns != 1 {
					t.Errorf("the grid around the scroll view has %d columns, want 1", grid.Columns)
				}
			}

			// the action bar and the footer stay outside the scrolled area
			for _, m := range []nagotest.Matcher{
				nagotest.Type[*proto.TextField](),
				nagotest.Label("Create new entry"),
				nagotest.Text("1-3 of 5 entries"),
				nagotest.Text("1 of 2"),
				nagotest.Label("Next page, currently page 1 of 2"),
				nagotest.Label("Previous page, currently page 1 of 2"),
			} {
				w.Find(m)
				scroll.FindAll(m).None()
			}

			// the footer is no row of the table: the rows are the entries of the page, and the row count tells the
			// header and all entries
			table := scroll.Find(nagotest.Type[*proto.Table]()).Node().Component.(*proto.Table)
			if got := len(table.Rows); got != 3 {
				t.Errorf("the table has %d rows, want the 3 entries of the page", got)
			}

			if table.RowCount != 6 {
				t.Errorf("the row count is %d, want 6 for the header and the 5 entries", table.RowCount)
			}

			for _, row := range table.Rows {
				if row.RowIndex > 6 {
					t.Errorf("a row has the index %d after the header and all entries", row.RowIndex)
				}
			}
		})
	}
}
