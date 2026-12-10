// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License
//
//gostrict:header
package ui

import (
	"go.wdy.de/nago/pkg/gostrict/std/js"
	nui "go.wdy.de/nago/presentation/ui"
)

// SegmentedOption is a segment of a segmented control, like ui.SegmentedOption of nago: the value, which the state
// holds, while it is chosen, and the label of its button.
type SegmentedOption struct {
	Value    string
	Label    string
	Disabled bool
}

// TSegmentedControl is a row of buttons, of which exactly one is chosen, see SegmentedControl.
type TSegmentedControl struct{ ref js.Ref }

func (TSegmentedControl) isView() {}

// SegmentedControl returns a row of buttons, of which the one is chosen, whose value the state holds, like
// ui.SegmentedControl of nago. It is meant for two to four short options, which are visible at once, e.g.
// "Tag | Woche | Monat"; use radio buttons for longer labels and a dropdown for more options. A click on a button sets
// the state to its value and calls its observers, a click on the chosen button changes nothing. Initialize the state
// to the value of one option: if it holds no value of an option, no button is chosen. The label is shown above the
// row, if it is not empty, and names the group of buttons for a screen reader.
//
//gostrict:host
func SegmentedControl(label string, state StringState, options ...SegmentedOption) TSegmentedControl {
	return TSegmentedControl{ref: wrap(nui.SegmentedControl(label, state.nago(), segmentedOptionsOf(options)...))}
}

// Append appends options after the existing ones, also several times, e.g. one in each pass of a loop over a list.
// It returns a new control; the receiver stays unchanged.
//
//gostrict:host
func (c TSegmentedControl) Append(options ...SegmentedOption) TSegmentedControl {
	return TSegmentedControl{ref: wrap(get[nui.TSegmentedControl](c.ref).Append(segmentedOptionsOf(options)...))}
}

// SupportingText sets the helper text below the row.
//
//gostrict:host
func (c TSegmentedControl) SupportingText(text string) TSegmentedControl {
	return TSegmentedControl{ref: wrap(get[nui.TSegmentedControl](c.ref).SupportingText(text))}
}

// Disabled disables all buttons.
//
//gostrict:host
func (c TSegmentedControl) Disabled(disabled bool) TSegmentedControl {
	return TSegmentedControl{ref: wrap(get[nui.TSegmentedControl](c.ref).Disabled(disabled))}
}

// Frame sets the size.
//
//gostrict:host
func (c TSegmentedControl) Frame(frame Frame) TSegmentedControl {
	return TSegmentedControl{ref: wrap(get[nui.TSegmentedControl](c.ref).Frame(frame.nago()))}
}
