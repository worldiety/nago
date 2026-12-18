// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"fmt"
	"log/slog"

	"go.wdy.de/nago/presentation/core"
)

// ViewWithSizeClass associates a view with a specific window size class.
// It allows defining different views for different screen sizes.
type ViewWithSizeClass struct {
	SizeClass core.WindowSizeClass // the size class this view is intended for
	View      func() core.View     // function that creates the view
}

// SizeClass creates a new ViewWithSizeClass from the given size class and view function.
func SizeClass(class core.WindowSizeClass, view func() core.View) ViewWithSizeClass {
	return ViewWithSizeClass{
		SizeClass: class,
		View:      view,
	}
}

// TViewThatMatches is a utility component (View That Matches).
// It selects the most appropriate view based on the current window's size class.
type TViewThatMatches struct {
	wnd     core.Window         // current window context
	matches []ViewWithSizeClass // candidate views for different size classes
}

// ViewThatMatches creates a TViewThatMatches for a window and a set of size-specific views.
func ViewThatMatches(wnd core.Window, matches ...ViewWithSizeClass) TViewThatMatches {
	return TViewThatMatches{
		wnd:     wnd,
		matches: matches,
	}
}

// Render renders the branch of the largest size class, which still fits the window. If the window is smaller than all
// branches, it renders the one of the smallest size class. If several branches have the same size class, the first one
// wins.
func (t TViewThatMatches) Render(ctx core.RenderContext) core.RenderNode {
	if len(t.matches) == 0 {
		panic("you must provide at least a single matcher")
	}

	class := t.wnd.Info().SizeClass
	if !class.Valid() {
		slog.Error("frontend has not submitted a window size class, assuming sm")
		class = core.SizeClassSmall
	}

	// The zero value of a size class is the small one, so only a pointer tells whether a branch has been found.
	var best *ViewWithSizeClass
	for i, match := range t.matches {
		if match.View == nil {
			panic(fmt.Errorf("match branch %v contains nil view, which is not allowed", match.SizeClass))
		}

		if match.SizeClass.Ordinal() <= class.Ordinal() && (best == nil || match.SizeClass.Ordinal() > best.SizeClass.Ordinal()) {
			best = &t.matches[i]
		}
	}

	if best == nil {
		// the window is smaller than all branches, so the smallest one is the nearest
		for i, match := range t.matches {
			if best == nil || match.SizeClass.Ordinal() < best.SizeClass.Ordinal() {
				best = &t.matches[i]
			}
		}
	}

	return best.View().Render(ctx)
}
