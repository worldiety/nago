// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package accessibility

import (
	"strconv"
	"strings"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// AriaRole is a WAI-ARIA role, which tells assistive technologies like screen readers what kind of
// element a component represents. See https://www.w3.org/TR/wai-aria/#role_definitions.
// Any valid role can be used, the declared constants are just the most common ones.
type AriaRole string

const (
	RoleAlert        AriaRole = "alert"
	RoleAlertDialog  AriaRole = "alertdialog"
	RoleArticle      AriaRole = "article"
	RoleBanner       AriaRole = "banner"
	RoleButton       AriaRole = "button"
	RoleCheckbox     AriaRole = "checkbox"
	RoleComplement   AriaRole = "complementary"
	RoleContentInfo  AriaRole = "contentinfo"
	RoleDialog       AriaRole = "dialog"
	RoleFigure       AriaRole = "figure"
	RoleGroup        AriaRole = "group"
	RoleHeading      AriaRole = "heading"
	RoleImg          AriaRole = "img"
	RoleLink         AriaRole = "link"
	RoleList         AriaRole = "list"
	RoleListBox      AriaRole = "listbox"
	RoleListItem     AriaRole = "listitem"
	RoleMain         AriaRole = "main"
	RoleMenu         AriaRole = "menu"
	RoleMenuItem     AriaRole = "menuitem"
	RoleNavigation   AriaRole = "navigation"
	RoleNone         AriaRole = "none"
	RoleOption       AriaRole = "option"
	RolePresentation AriaRole = "presentation"
	RoleProgressBar  AriaRole = "progressbar"
	RoleRadio        AriaRole = "radio"
	RoleRadioGroup   AriaRole = "radiogroup"
	RoleRegion       AriaRole = "region"
	RoleSearch       AriaRole = "search"
	RoleSeparator    AriaRole = "separator"
	RoleSlider       AriaRole = "slider"
	RoleStatus       AriaRole = "status"
	RoleSwitch       AriaRole = "switch"
	RoleTab          AriaRole = "tab"
	RoleTabList      AriaRole = "tablist"
	RoleTabPanel     AriaRole = "tabpanel"
	RoleTimer        AriaRole = "timer"
	RoleToolbar      AriaRole = "toolbar"
	RoleTooltip      AriaRole = "tooltip"
)

// TAccessible is a utility component (Accessible).
// It wraps an arbitrary view and annotates it with WAI-ARIA attributes like a role, aria-hidden or
// aria-valuetext, so that assistive technologies like screen readers can understand the content.
// The attributes are applied directly to the content, no additional element is introduced.
type TAccessible[T core.View] struct {
	content     T
	role        AriaRole
	label       string
	labelledBy  []string
	hidden      bool
	valueText   string
	valueNow    string
	valueMin    string
	valueMax    string
	expanded    string
	selected    string
	pressed     string
	disabled    string
	description string
	describedBy []string
	setSize     string
	posInSet    string
	invalid     bool
}

// Accessible wraps the given content to annotate it with WAI-ARIA attributes.
func Accessible[T core.View](content T) TAccessible[T] {
	return TAccessible[T]{content: content}
}

// Role sets the WAI-ARIA role.
func (c TAccessible[T]) Role(role AriaRole) TAccessible[T] {
	c.role = role
	return c
}

// Label sets the aria-label, which defines the accessible name.
func (c TAccessible[T]) Label(label string) TAccessible[T] {
	c.label = label
	return c
}

// LabelledBy sets the aria-labelledby to the ids of the components which label this component.
func (c TAccessible[T]) LabelledBy(ids ...string) TAccessible[T] {
	c.labelledBy = ids
	return c
}

// Hidden sets the aria-hidden, which removes the content from the accessibility tree,
// e.g. for decorative content. The content is still visible.
func (c TAccessible[T]) Hidden(hidden bool) TAccessible[T] {
	c.hidden = hidden
	return c
}

// ValueText sets the aria-valuetext, which is a human readable alternative of the current value of
// a range widget, e.g. "3 of 5 steps" or "medium".
func (c TAccessible[T]) ValueText(text string) TAccessible[T] {
	c.valueText = text
	return c
}

// ValueNow sets the aria-valuenow, which is the current value of a range widget.
func (c TAccessible[T]) ValueNow(v float64) TAccessible[T] {
	c.valueNow = formatAriaFloat(v)
	return c
}

// ValueRange sets the aria-valuemin and aria-valuemax of a range widget.
func (c TAccessible[T]) ValueRange(minValue, maxValue float64) TAccessible[T] {
	c.valueMin = formatAriaFloat(minValue)
	c.valueMax = formatAriaFloat(maxValue)
	return c
}

// Expanded sets the aria-expanded, which tells whether the controlled content is expanded or collapsed.
func (c TAccessible[T]) Expanded(expanded bool) TAccessible[T] {
	c.expanded = strconv.FormatBool(expanded)
	return c
}

// Selected sets the aria-selected, e.g. of a tab or an option.
func (c TAccessible[T]) Selected(selected bool) TAccessible[T] {
	c.selected = strconv.FormatBool(selected)
	return c
}

// Pressed sets the aria-pressed, which turns a button into a toggle button and tells whether it is pressed,
// e.g. the currently chosen entry of a group of buttons. Keep the native button role, because the aria-selected
// of a [RoleOption] is only operable with the arrow keys of a [RoleListBox].
func (c TAccessible[T]) Pressed(pressed bool) TAccessible[T] {
	c.pressed = strconv.FormatBool(pressed)
	return c
}

// Disabled sets the aria-disabled, which tells that the content is perceivable but not operable.
func (c TAccessible[T]) Disabled(disabled bool) TAccessible[T] {
	c.disabled = strconv.FormatBool(disabled)
	return c
}

// Description sets the aria-description, which is a human readable description of the content.
func (c TAccessible[T]) Description(description string) TAccessible[T] {
	c.description = description
	return c
}

// DescribedBy sets the aria-describedby to the ids of the components which describe this component.
func (c TAccessible[T]) DescribedBy(ids ...string) TAccessible[T] {
	c.describedBy = ids
	return c
}

// Position sets the aria-posinset and aria-setsize, which tell the 1-based position of an item and the total
// number of items in its set, e.g. a [RoleListItem] within a [RoleList]. Use this, if only a part of the items is
// present, e.g. due to pagination, so that screen readers announce the position within all items.
func (c TAccessible[T]) Position(pos, size int) TAccessible[T] {
	c.posInSet = strconv.Itoa(pos)
	c.setSize = strconv.Itoa(size)
	return c
}

// Invalid sets the aria-invalid, which tells that the content has an error.
func (c TAccessible[T]) Invalid(invalid bool) TAccessible[T] {
	c.invalid = invalid
	return c
}

// Render builds and returns the protocol representation of the accessible wrapper.
// Absent content stays absent, as in a stack: if the content is nil or renders nil, the wrapper renders nil
// too, because the attributes have no element to apply to.
func (c TAccessible[T]) Render(ctx core.RenderContext) core.RenderNode {
	if any(c.content) == nil {
		return nil
	}

	content := c.content.Render(ctx)
	if content == nil {
		return nil
	}

	return &proto.Accessible{
		Content:     content,
		Role:        proto.Str(c.role),
		Label:       proto.Str(c.label),
		LabelledBy:  proto.Str(strings.Join(c.labelledBy, " ")),
		Hidden:      proto.Bool(c.hidden),
		ValueText:   proto.Str(c.valueText),
		ValueNow:    proto.Str(c.valueNow),
		ValueMin:    proto.Str(c.valueMin),
		ValueMax:    proto.Str(c.valueMax),
		Expanded:    proto.Str(c.expanded),
		Selected:    proto.Str(c.selected),
		Pressed:     proto.Str(c.pressed),
		Disabled:    proto.Str(c.disabled),
		Description: proto.Str(c.description),
		DescribedBy: proto.Str(strings.Join(c.describedBy, " ")),
		SetSize:     proto.Str(c.setSize),
		PosInSet:    proto.Str(c.posInSet),
		Invalid:     proto.Bool(c.invalid),
	}
}

func formatAriaFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
