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

// TDurationField is a text field for a duration in hours and minutes, which the user types, see DurationField.
type TDurationField struct{ ref js.Ref }

func (TDurationField) isView() {}

// DurationField returns a text field for a duration in hours and minutes, which the user types without a dialog,
// like ui.DurationField of nago. The state holds the duration as H:MM, e.g. 1:30, 0:45 or 12:00, "" for an empty
// field or, if the text is no duration, the text as typed, and the field then shows an error text; check the state
// before saving it. The field reads 1:30 (hours and minutes), 1,5 or 1.5 (decimal hours, rounded to the minute), 8
// or 12 (hours), 130 (H:MM), 0130 (HH:MM), 90 min (minutes) and 2h (hours); the hours have at most four digits. It
// rewrites what has been typed only at the complete forms H:MM, HH:MM and four digits, e.g. 0130 to 1:30. The
// observers of the state are called, when its value changes, and a state, which has been set from outside, is shown
// as it is.
//
//gostrict:host
func DurationField(label string, state StringState) TDurationField {
	return TDurationField{ref: wrap(nui.DurationField(label, state.nago()))}
}

// SupportingText sets the helper text below the field.
//
//gostrict:host
func (c TDurationField) SupportingText(text string) TDurationField {
	return TDurationField{ref: wrap(get[nui.TDurationField](c.ref).SupportingText(text))}
}

// ErrorText sets the error message below the field. A text, which is not empty, replaces the error text of the
// field, an empty text does not.
//
//gostrict:host
func (c TDurationField) ErrorText(text string) TDurationField {
	return TDurationField{ref: wrap(get[nui.TDurationField](c.ref).ErrorText(text))}
}

// Disabled enables or disables the field.
//
//gostrict:host
func (c TDurationField) Disabled(disabled bool) TDurationField {
	return TDurationField{ref: wrap(get[nui.TDurationField](c.ref).Disabled(disabled))}
}

// Frame sets the size.
//
//gostrict:host
func (c TDurationField) Frame(frame Frame) TDurationField {
	return TDurationField{ref: wrap(get[nui.TDurationField](c.ref).Frame(frame.nago()))}
}

// Placeholder sets the text, which an empty field shows.
//
//gostrict:host
func (c TDurationField) Placeholder(placeholder string) TDurationField {
	return TDurationField{ref: wrap(get[nui.TDurationField](c.ref).Placeholder(placeholder))}
}
