// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"fmt"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// TestViewThatMatches: the branch of the largest size class, which still fits the window, wins, also if the window has
// a size class without a branch. If the window is smaller than all branches, the smallest one wins.
func TestViewThatMatches(t *testing.T) {
	branches := map[core.NavigationPath][]core.WindowSizeClass{
		"sm-lg":     {core.SizeClassSmall, core.SizeClassLarge},
		"sm-md":     {core.SizeClassSmall, core.SizeClassMedium},
		"md":        {core.SizeClassMedium},
		"xl-lg":     {core.SizeClassXL, core.SizeClassLarge},
		"2xl-sm-md": {core.SizeClass2XL, core.SizeClassSmall, core.SizeClassMedium},
		"sm-sm":     {core.SizeClassSmall, core.SizeClassSmall},
	}

	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.ui.viewthatmatchestest")
		for path, classes := range branches {
			cfg.RootView(path, func(wnd core.Window) core.View {
				var matches []ui.ViewWithSizeClass
				for i, class := range classes {
					matches = append(matches, ui.SizeClass(class, func() core.View {
						return ui.Text(fmt.Sprintf("branch %d", i))
					}))
				}

				return ui.ViewThatMatches(wnd, matches...)
			})
		}
	})

	tests := []struct {
		path  core.NavigationPath
		width int
		want  int
	}{
		{"sm-lg", 500, 0},
		{"sm-lg", 900, 0},
		{"sm-lg", 1100, 1},
		{"sm-lg", 1600, 1},
		{"sm-md", 500, 0},
		{"sm-md", 900, 1},
		{"md", 500, 0},
		{"xl-lg", 500, 1},
		{"xl-lg", 1100, 1},
		{"xl-lg", 1300, 0},
		{"2xl-sm-md", 1100, 2},
		{"2xl-sm-md", 1600, 0},
		{"sm-sm", 900, 0},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s/%d", tt.path, tt.width), func(t *testing.T) {
			w := app.Open(t, nil, tt.path, nagotest.Size(tt.width, 800))
			w.Find(nagotest.Text(fmt.Sprintf("branch %d", tt.want)))
		})
	}
}
