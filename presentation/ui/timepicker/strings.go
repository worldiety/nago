// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package timepicker

import (
	"github.com/worldiety/i18n"
	"golang.org/x/text/language"
)

// strIncrease, strDecrease and strUnit are the texts of the units of the dialog: the accessibility labels of the
// buttons, which increase or decrease a unit by one, and the label of the field of a unit.
var (
	strIncrease = map[string]i18n.VarStrHnd{
		unitDay: i18n.MustVarString(
			"nago.timepicker.day.increase",
			i18n.Values{language.English: "Increase days, currently {value}", language.German: "Tage erhöhen, aktuell {value}"},
			i18n.LocalizationHint("Accessibility label of the button, which increases the days of a duration by one."),
		),
		unitHour: i18n.MustVarString(
			"nago.timepicker.hour.increase",
			i18n.Values{language.English: "Increase hours, currently {value}", language.German: "Stunden erhöhen, aktuell {value}"},
			i18n.LocalizationHint("Accessibility label of the button, which increases the hours of a duration by one."),
		),
		unitMin: i18n.MustVarString(
			"nago.timepicker.min.increase",
			i18n.Values{language.English: "Increase minutes, currently {value}", language.German: "Minuten erhöhen, aktuell {value}"},
			i18n.LocalizationHint("Accessibility label of the button, which increases the minutes of a duration by one."),
		),
		unitSec: i18n.MustVarString(
			"nago.timepicker.sec.increase",
			i18n.Values{language.English: "Increase seconds, currently {value}", language.German: "Sekunden erhöhen, aktuell {value}"},
			i18n.LocalizationHint("Accessibility label of the button, which increases the seconds of a duration by one."),
		),
	}

	strDecrease = map[string]i18n.VarStrHnd{
		unitDay: i18n.MustVarString(
			"nago.timepicker.day.decrease",
			i18n.Values{language.English: "Decrease days, currently {value}", language.German: "Tage verringern, aktuell {value}"},
			i18n.LocalizationHint("Accessibility label of the button, which decreases the days of a duration by one."),
		),
		unitHour: i18n.MustVarString(
			"nago.timepicker.hour.decrease",
			i18n.Values{language.English: "Decrease hours, currently {value}", language.German: "Stunden verringern, aktuell {value}"},
			i18n.LocalizationHint("Accessibility label of the button, which decreases the hours of a duration by one."),
		),
		unitMin: i18n.MustVarString(
			"nago.timepicker.min.decrease",
			i18n.Values{language.English: "Decrease minutes, currently {value}", language.German: "Minuten verringern, aktuell {value}"},
			i18n.LocalizationHint("Accessibility label of the button, which decreases the minutes of a duration by one."),
		),
		unitSec: i18n.MustVarString(
			"nago.timepicker.sec.decrease",
			i18n.Values{language.English: "Decrease seconds, currently {value}", language.German: "Sekunden verringern, aktuell {value}"},
			i18n.LocalizationHint("Accessibility label of the button, which decreases the seconds of a duration by one."),
		),
	}

	strUnit = map[string]i18n.StrHnd{
		unitDay: i18n.MustString(
			"nago.timepicker.day.label",
			i18n.Values{language.English: "Days", language.German: "Tage"},
			i18n.LocalizationHint("Label beside the field for the days of a duration. Keep it short."),
		),
		unitHour: i18n.MustString(
			"nago.timepicker.hour.label",
			i18n.Values{language.English: "Hrs.", language.German: "Std."},
			i18n.LocalizationHint("Label beside the field for the hours of a duration. Keep it as short as an abbreviation."),
		),
		unitMin: i18n.MustString(
			"nago.timepicker.min.label",
			i18n.Values{language.English: "Min.", language.German: "Min."},
			i18n.LocalizationHint("Label beside the field for the minutes of a duration. Keep it as short as an abbreviation."),
		),
		unitSec: i18n.MustString(
			"nago.timepicker.sec.label",
			i18n.Values{language.English: "Sec.", language.German: "Sek."},
			i18n.LocalizationHint("Label beside the field for the seconds of a duration. Keep it as short as an abbreviation."),
		),
	}
)
