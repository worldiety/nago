// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui/accessibility"
)

// SegmentedOption is a segment of a [SegmentedControl]: the value, which the state holds, while it is chosen, and the
// label of its button.
type SegmentedOption struct {
	Value    string
	Label    string
	Disabled bool
}

// TSegmentedControl is a basic component (Segmented Control).
// It is a row of two to four buttons, of which exactly one is chosen, e.g. "Tag | Woche | Monat". See
// [SegmentedControl].
type TSegmentedControl struct {
	label          string
	state          *core.State[string]
	options        []SegmentedOption
	tail           *segmentsTail
	supportingText string
	disabled       bool
	frame          Frame
}

// segmentsTail is the number of options, which are used of an array of options: a value with exactly as many options
// owns the end of the array.
type segmentsTail struct {
	n int
}

// SegmentedControl returns a row of buttons, of which the one is chosen, whose value the state holds. It is meant for
// two to four short options, which are visible at once, e.g. "Tag | Woche | Monat"; use a [RadioButtonField] for
// longer labels and a dropdown for more options. A click on a button sets the state to its value and calls its
// observers, a click on the chosen button changes nothing. Initialize the state to the value of one option: if it
// holds no value of an option, no button is chosen.
//
// For assistive technologies, the row is a group named by the label, whose buttons tell, whether they are pressed.
// The label is shown above the row, if it is not empty.
func SegmentedControl(label string, state *core.State[string], options ...SegmentedOption) TSegmentedControl {
	return TSegmentedControl{label: label, state: state, options: options}
}

// Append appends options after the existing ones, also several times, e.g. one in each pass of a loop over a list.
// It returns a new control; the receiver and every other value, which shares its options, stay unchanged, and so does
// a slice passed to [SegmentedControl]. A loop of n appends takes linear time.
func (c TSegmentedControl) Append(options ...SegmentedOption) TSegmentedControl {
	if len(options) == 0 {
		return c
	}

	if c.tail == nil || c.tail.n != len(c.options) {
		// another value appended to the shared array already or the array belongs to the caller: copy, so that
		// neither sees the new options
		own := make([]SegmentedOption, len(c.options), len(c.options)+len(options))
		copy(own, c.options)
		c.options = own
		c.tail = &segmentsTail{}
	}

	c.options = append(c.options, options...)
	c.tail.n = len(c.options)
	return c
}

// SupportingText sets the helper text below the row.
func (c TSegmentedControl) SupportingText(text string) TSegmentedControl {
	c.supportingText = text
	return c
}

// Disabled disables all buttons.
func (c TSegmentedControl) Disabled(disabled bool) TSegmentedControl {
	c.disabled = disabled
	return c
}

// Frame sets the layout frame of the control.
func (c TSegmentedControl) Frame(frame Frame) TSegmentedControl {
	c.frame = frame
	return c
}

// Render builds the row of buttons.
func (c TSegmentedControl) Render(ctx core.RenderContext) core.RenderNode {
	chosen := ""
	if c.state != nil {
		chosen = c.state.Get()
	}

	buttons := make([]core.View, 0, len(c.options))
	for _, o := range c.options {
		pressed := c.state != nil && o.Value == chosen
		style := StyleButtonTertiary
		if pressed {
			style = StyleButtonPrimary
		}

		var action func()
		if c.state != nil {
			state, value := c.state, o.Value
			action = func() {
				if state.Get() == value {
					return
				}

				state.Set(value)
				state.Notify() // delegate the observable event, because it was caused by the ui
			}
		}

		btn := Button(style, action).Title(o.Label).Disabled(c.disabled || o.Disabled || action == nil)
		if c.state != nil {
			// a click on a former tree reaches the button of the same value
			btn = btn.Key("nago.segmented."+c.state.ID(), o.Value)
		}

		buttons = append(buttons, accessibility.Accessible(btn).Pressed(pressed))
	}

	return VStack(
		If(c.label != "", accessibility.Accessible(Text(c.label).Font(Font{Size: "0.875rem"})).Hidden(true)),
		accessibility.Accessible(
			HStack(buttons...).
				Gap(L4).
				Padding(Padding{}.All(L4)).
				Border(Border{}.Radius(L20).Width(L1).Color(ColorLine)),
		).Role(accessibility.RoleGroup).Label(c.label).Description(c.supportingText),
		If(c.supportingText != "", accessibility.Accessible(Text(c.supportingText).Font(Font{Size: "0.75rem"}).Color(ST0)).Hidden(true)),
	).Alignment(Leading).
		Gap(L4).
		Frame(c.frame).
		Render(ctx)
}
