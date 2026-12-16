// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"cmp"
	"fmt"
	"math/rand"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui/accessibility"
)

// TToggleField is a composite component (Toggle Field).
// This component combines a toggle with form-related elements such as
// a label, supporting text, and error messages.
type TToggleField struct {
	id                 string
	label              string            // label displayed next to the toggle
	value              bool              // initial toggle state (true = on, false = off)
	inputValue         *core.State[bool] // optional bound state for two-way binding
	supportingText     string            // optional hint or helper text
	errorText          string            // optional validation error message
	disabled           bool              // disables interaction when true
	invisible          bool              // hides the field when true
	padding            Padding           // custom inner padding
	frame              Frame             // layout frame
	border             Border            // border styling
	keyboardOptions    TKeyboardOptions  // keyboard configuration
	accessibilityLabel string            // accessible name of the toggle, empty for the label
}

// A ToggleField aggregates a toggle together with form field typical labels, hints and error texts.
func ToggleField(label string, value bool) TToggleField {
	return TToggleField{
		label: label,
		value: value,
	}
}

func (c TToggleField) Label(label string) TToggleField {
	c.label = label
	return c
}

func (c TToggleField) Value(value bool) TToggleField {
	c.value = value
	return c
}

// ID sets the ID of the toggle field
func (c TToggleField) ID(id string) TToggleField {
	c.id = id
	return c
}

// Padding sets the inner padding of the toggle field.
func (c TToggleField) Padding(padding Padding) DecoredView {
	c.padding = padding
	return c
}

// Frame sets the layout frame of the toggle field.
func (c TToggleField) Frame(frame Frame) DecoredView {
	c.frame = frame
	return c
}

// WithFrame modifies the layout frame using the provided function.
func (c TToggleField) WithFrame(fn func(Frame) Frame) DecoredView {
	c.frame = fn(c.frame)
	return c
}

// Border sets the border styling of the toggle field.
func (c TToggleField) Border(border Border) DecoredView {
	c.border = border
	return c
}

// Visible controls the visibility of the toggle field.
func (c TToggleField) Visible(visible bool) DecoredView {
	c.invisible = !visible
	return c
}

// AccessibilityLabel sets the accessible name of the toggle, which screen readers announce instead of the visible
// label, e.g. if the label is empty or ambiguous. If empty, screen readers announce the label.
func (c TToggleField) AccessibilityLabel(label string) DecoredView {
	c.accessibilityLabel = label
	return c
}

// InputValue binds the toggle field to a reactive state for two-way binding.
func (c TToggleField) InputValue(inputValue *core.State[bool]) TToggleField {
	c.inputValue = inputValue
	return c
}

// SupportingText sets optional supporting text displayed below the field.
func (c TToggleField) SupportingText(text string) TToggleField {
	c.supportingText = text
	return c
}

// ErrorText sets the error message displayed when validation fails.
func (c TToggleField) ErrorText(text string) TToggleField {
	c.errorText = text
	return c
}

// Disabled sets the disabled state of the toggle field
func (c TToggleField) Disabled(disabled bool) TToggleField {
	c.disabled = disabled
	return c
}

// Render builds and returns the visual representation of the toggle field.
func (c TToggleField) Render(context core.RenderContext) core.RenderNode {
	if c.id == "" && c.inputValue != nil {
		// random id fallback, which is kept stable across render cycles, so that the focus can be restored
		c.id = core.DerivedState[string](c.inputValue, ".tgf.id").Init(func() string {
			return fmt.Sprintf("cb%d", rand.Intn(999999999999))
		}).Get()
	}

	labelFor := c.id
	opacity := 1.0
	if c.disabled {
		labelFor = ""
		opacity = 0.6
	}

	ariaDescription := c.errorText
	if ariaDescription == "" {
		ariaDescription = c.supportingText
	}

	// Under layout pressure, the toggle keeps its size, while the texts wrap and break even long words, so that
	// they shrink beside the toggle instead of overflowing. The toggle stays at the first line of the label.
	return HStack(
		accessibility.Accessible(
			Toggle(c.value).
				ID(c.id).
				Disabled(c.disabled).
				InputChecked(c.inputValue),
		).
			Role(accessibility.RoleSwitch).
			Label(cmp.Or(c.accessibilityLabel, c.label)).
			Description(ariaDescription).
			Invalid(c.errorText != ""),
		accessibility.Accessible(
			VStack(
				Text(c.label).WordBreak(WordBreakBreakWord).LabelFor(labelFor),
				IfElse(c.errorText == "",
					Text(c.supportingText).Font(Font{Size: "0.75rem"}).Color(ST0).WordBreak(WordBreakBreakWord).LabelFor(labelFor),
					Text(c.errorText).Font(Font{Size: "0.75rem"}).Color(SE0).WordBreak(WordBreakBreakWord).LabelFor(labelFor),
				),
			).Alignment(Leading).Opacity(opacity),
		).Hidden(true),
	).Alignment(TopLeading).
		Gap(L8).
		Border(c.border).
		Visible(!c.invisible).
		Padding(c.padding).
		Frame(c.frame).Render(context)
}
