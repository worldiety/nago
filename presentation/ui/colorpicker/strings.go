// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package colorpicker

import (
	"github.com/worldiety/i18n"
	"golang.org/x/text/language"
)

var (
	strCurrentX = i18n.MustVarString(
		"nago.colorpicker.current_x",
		i18n.Values{
			language.English: "currently {name}",
			language.German:  "aktuell {name}",
		},
		i18n.LocalizationHint("Part of the accessibility label of a color picker field, which names the selected color, e.g. 'Background, currently red, open color selection'. It follows a comma, thus it starts lowercase."),
	)

	strNothingSelected = i18n.MustString(
		"nago.colorpicker.nothing_selected",
		i18n.Values{
			language.English: "nothing selected",
			language.German:  "nichts ausgewählt",
		},
		i18n.LocalizationHint("Part of the accessibility label of a color picker field without a selected color, e.g. 'Background, nothing selected, open color selection'. It follows a comma, thus it starts lowercase."),
	)

	strOpenColorSelection = i18n.MustString(
		"nago.colorpicker.open_color_selection",
		i18n.Values{
			language.English: "open color selection",
			language.German:  "Farbauswahl öffnen",
		},
		i18n.LocalizationHint("Last part of the accessibility label of a color picker field, which tells that it opens a dialog to select a color. It follows a comma."),
	)

	strSelectColor = i18n.MustString(
		"nago.colorpicker.select_color",
		i18n.Values{
			language.English: "Select color",
			language.German:  "Farbe wählen",
		},
		i18n.LocalizationHint("Title of the button in the dialog of a color picker, which applies the chosen color."),
	)

	strCustomColor = i18n.MustString(
		"nago.colorpicker.custom_color",
		i18n.Values{
			language.English: "Custom color",
			language.German:  "Eigene Farbe",
		},
		i18n.LocalizationHint("Label of the text field in the dialog of a color picker, into which a user types a color as hex code."),
	)

	strHexCodeHint = i18n.MustString(
		"nago.colorpicker.hex_code_hint",
		i18n.Values{
			language.English: "Hex code (e.g. #FF0000)",
			language.German:  "Hexcode (z. B. #FF0000)",
		},
		i18n.LocalizationHint("Supporting text of the text field for a custom color in the dialog of a color picker."),
	)

	strInvalidHexCode = i18n.MustString(
		"nago.colorpicker.invalid_hex_code",
		i18n.Values{
			language.English: "Invalid hex code (e.g. #FF0000)",
			language.German:  "Ungültiger Hexcode (z. B. #FF0000)",
		},
		i18n.LocalizationHint("Error text of the text field for a custom color in the dialog of a color picker, if the typed text is no valid hex code."),
	)
)
