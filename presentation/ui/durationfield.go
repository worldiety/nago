// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"fmt"
	"strings"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/presentation/core"
	"golang.org/x/text/language"
)

// StrDurationFieldInvalid is the error text of a [DurationField], whose state holds no duration.
var StrDurationFieldInvalid = i18n.MustString(
	"nago.durationfield.invalid",
	i18n.Values{
		language.German:  "Keine gültige Dauer, z. B. 1:30, 130 oder 1,5.",
		language.English: "Not a valid duration, e.g. 1:30, 130 or 1.5.",
	},
	i18n.LocalizationHint("This text is shown below a field, into which a user types a duration in hours and minutes, if the typed text is no duration."),
)

// TDurationField is a basic component (Duration Field).
// It is a text field for a duration in hours and minutes, which the user types without a dialog, e.g. 1:30, 130 or
// 1,5. See [DurationField].
type TDurationField struct {
	label          string
	state          *core.State[string]
	supportingText string
	errorText      string
	placeholder    string
	disabled       bool
	frame          Frame
}

// DurationField returns a text field for a duration in hours and minutes, which the user types, bound to the state.
// It is the counterpart of [TimeField] for a duration, which is not limited to a day, and needs no dialog like the
// time picker.
//
// The state holds the duration as H:MM, e.g. 1:30, 0:45 or 12:00 (the hours without a leading zero, the minutes with
// two digits), "" for an empty field or, if the text is no duration, the text as typed; the field then shows an error
// text, so a use case must check the state before it saves it. The field reads (spaces at the edges and between the
// number and its unit do not count, letters may be upper or lower case):
//   - with ":" hours and minutes, the minutes at most 59 (1:30, 1:5 is 1:05, "1:" is 1:00, ":45" is 0:45);
//   - with "," or "." hours with a decimal fraction, rounded to the minute (1,5 is 1:30, 0.25 is 0:15, 1,33 is 1:20);
//   - without a separator one or two digits as hours (8 is 8:00, 12 is 12:00), three digits as H:MM, if MM is at most
//     59, else as HH:M (130 is 1:30, 190 is 19:00), four digits as HH:MM (0130 is 1:30), so each beginning of a valid
//     duration is a duration, and typing 0130 shows no error on the way;
//   - a number with the unit "min" (also "m" or "mi") as minutes (90 min is 1:30), with the unit "h" as hours,
//     also with ":" or a decimal fraction (2h is 2:00, 1,5 h is 1:30).
//
// The hours have at most four digits, there is no negative duration. The field shows what has been typed and
// rewrites it only at the complete forms H:MM, HH:MM and four digits, e.g. 01:30 and 0130 to 1:30, but not 1,5 or
// 130, which are still being typed. The observers of the state are called, when its value changes. A state, which has
// been set from outside, is shown as it is. The field does not debounce, it shows the keyboard for phone numbers,
// which keeps the text as typed, and it sets no state, while it renders.
func DurationField(label string, state *core.State[string]) TDurationField {
	return TDurationField{label: label, state: state}
}

// SupportingText sets the helper text below the field.
func (c TDurationField) SupportingText(text string) TDurationField {
	c.supportingText = text
	return c
}

// ErrorText sets the error message below the field. A text, which is not empty, replaces the error text of the
// field, an empty text does not.
func (c TDurationField) ErrorText(text string) TDurationField {
	c.errorText = text
	return c
}

// Placeholder sets the text, which an empty field shows.
func (c TDurationField) Placeholder(placeholder string) TDurationField {
	c.placeholder = placeholder
	return c
}

// Disabled enables or disables the field.
func (c TDurationField) Disabled(disabled bool) TDurationField {
	c.disabled = disabled
	return c
}

// Frame sets the layout frame of the field.
func (c TDurationField) Frame(frame Frame) TDurationField {
	c.frame = frame
	return c
}

// Render builds the text field.
func (c TDurationField) Render(ctx core.RenderContext) core.RenderNode {
	var input *core.State[string]
	var value, text string
	if c.state != nil {
		state := c.state
		// the text as typed, which the field sends; only its observer writes the bound state
		input = core.DerivedState[string](state, ".durationfield")
		input.Observe(func(typed string) {
			if v := durationFieldValue(typed); v != state.Get() {
				state.Set(v)
				state.Notify() // delegate the observable event, because it was caused by the ui
			}

			// keep the shown text, so that typing a complete form again, e.g. 1:30 after 01:30, renders and is
			// rewritten again, without setting the state during the render
			input.Set(durationFieldText(typed))
		})

		value = state.Get()
		text = value
		if typed := input.Get(); durationFieldValue(typed) == value {
			// the state is still what has been typed, otherwise it has been set from outside and is shown as it is
			text = durationFieldText(typed)
		}
	}

	errorText := c.errorText
	if errorText == "" {
		if _, ok := parseDuration(value); !ok && strings.TrimSpace(value) != "" {
			errorText = StrDurationFieldInvalid.Get(ctx.Window())
		}
	}

	return TextField(c.label, text).
		InputValue(input).
		KeyboardType(KeyboardPhone).
		Debounce(false).
		SupportingText(c.supportingText).
		ErrorText(errorText).
		Placeholder(c.placeholder).
		Disabled(c.disabled).
		Frame(c.frame).
		Render(ctx)
}

// durationFieldValue returns the value of the state of a [DurationField] for the typed text: H:MM for a duration, ""
// for an empty text or one of spaces, and otherwise the text as typed.
func durationFieldValue(typed string) string {
	if strings.TrimSpace(typed) == "" {
		return ""
	}

	if minutes, ok := parseDuration(typed); ok {
		return formatDuration(minutes)
	}

	return typed
}

// durationFieldText returns the text, which a [DurationField] shows for the typed text: H:MM for the complete forms
// H:MM and HH:MM (with ":" and two digits of minutes, without a unit) and four digits, otherwise the text as typed.
func durationFieldText(typed string) string {
	minutes, ok := parseDuration(typed)
	if !ok {
		return typed
	}

	s := strings.TrimSpace(typed)
	complete := len(s) == 4 && isDigits(s)
	if i := strings.IndexByte(s, ':'); i >= 0 {
		complete = len(s)-i-1 == 2 && isDigits(s[i+1:])
	}

	if !complete {
		return typed
	}

	return formatDuration(minutes)
}

// formatDuration writes minutes as H:MM.
func formatDuration(minutes int) string {
	return fmt.Sprintf("%d:%02d", minutes/60, minutes%60)
}

// maxDurationHourDigits is the largest number of digits of the hours of a [DurationField].
const maxDurationHourDigits = 4

// parseDuration reads a typed duration after the rules of [DurationField] as minutes. An empty text is no duration.
func parseDuration(typed string) (minutes int, ok bool) {
	s := strings.ToLower(strings.TrimSpace(typed))
	switch {
	case strings.HasSuffix(s, "min"):
		return parseDurationMinutes(strings.TrimSuffix(s, "min"))
	case strings.HasSuffix(s, "mi"):
		return parseDurationMinutes(strings.TrimSuffix(s, "mi"))
	case strings.HasSuffix(s, "m"):
		return parseDurationMinutes(strings.TrimSuffix(s, "m"))
	case strings.HasSuffix(s, "h"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "h"))
		if strings.IndexByte(s, ':') < 0 && strings.IndexAny(s, ",.") < 0 {
			// a whole number of hours, also with three or four digits
			if s == "" || len(s) > maxDurationHourDigits || !isDigits(s) {
				return 0, false
			}

			return digitsValue(s) * 60, true
		}
	}

	if i := strings.IndexByte(s, ':'); i >= 0 {
		h, m := s[:i], s[i+1:]
		if h == "" && m == "" || len(h) > maxDurationHourDigits || len(m) > 2 || !isDigits(h) || !isDigits(m) {
			return 0, false
		}

		if digitsValue(m) > 59 {
			return 0, false
		}

		return digitsValue(h)*60 + digitsValue(m), true
	}

	if i := strings.IndexAny(s, ",."); i >= 0 {
		return parseDecimalHours(s[:i], s[i+1:])
	}

	if !isDigits(s) {
		return 0, false
	}

	switch len(s) {
	case 1, 2:
		return digitsValue(s) * 60, true
	case 3:
		if mm := digitsValue(s[1:]); mm <= 59 {
			return digitsValue(s[:1])*60 + mm, true
		}

		return digitsValue(s[:2])*60 + digitsValue(s[2:]), true
	case 4:
		if mm := digitsValue(s[2:]); mm <= 59 {
			return digitsValue(s[:2])*60 + mm, true
		}
	}

	return 0, false
}

// parseDurationMinutes reads a whole number of minutes in front of its unit.
func parseDurationMinutes(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxDurationHourDigits+2 || !isDigits(s) {
		return 0, false
	}

	return digitsValue(s), true
}

// maxDurationFractionDigits is the largest number of digits of the fraction of decimal hours, which keeps their
// minutes within an int on every platform.
const maxDurationFractionDigits = 6

// parseDecimalHours reads hours with a decimal fraction, e.g. 1 and 5 for 1,5 hours, rounded half up to the minute.
func parseDecimalHours(whole, fraction string) (int, bool) {
	if whole == "" && fraction == "" || len(whole) > maxDurationHourDigits || len(fraction) > maxDurationFractionDigits ||
		!isDigits(whole) || !isDigits(fraction) {
		return 0, false
	}

	scale := 1
	for range fraction {
		scale *= 10
	}

	// fraction/scale hours are fraction*60/scale minutes, rounded half up; scale is even, if there is a fraction
	return digitsValue(whole)*60 + (digitsValue(fraction)*60+scale/2)/scale, true
}
