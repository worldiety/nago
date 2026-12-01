// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package picker

import (
	"github.com/worldiety/i18n"
	"golang.org/x/text/language"
)

var (
	strNothingSelected = i18n.MustString(
		"nago.picker.nothing_selected",
		i18n.Values{
			language.English: "nothing selected",
			language.German:  "nichts gewählt",
		},
		i18n.LocalizationHint("Shown in a picker field, if no entry is selected. It follows the label of the field in its accessibility label, e.g. 'Groups, nothing selected', thus it starts lowercase."),
	)

	strXSelected = i18n.MustVarString(
		"nago.picker.x_selected",
		i18n.Values{
			language.English: "{count} selected",
			language.German:  "{count} gewählt",
		},
		i18n.LocalizationHint("Shown in a picker field, if more than one entry is selected, e.g. '3 selected'."),
	)

	strSelectAll = i18n.MustString(
		"nago.picker.select_all",
		i18n.Values{
			language.English: "select all",
			language.German:  "alles auswählen",
		},
		i18n.LocalizationHint("Label of a checkbox in the dialog of a picker, which selects or deselects all entries."),
	)

	strOptions = i18n.MustString(
		"nago.picker.options",
		i18n.Values{
			language.English: "Options",
			language.German:  "Optionsfelder",
		},
		i18n.LocalizationHint("Accessibility label of the list of checkboxes or radio buttons in the dialog of a picker."),
	)

	strNoEntries = i18n.MustString(
		"nago.picker.no_entries",
		i18n.Values{
			language.English: "There are no entries yet.",
			language.German:  "Es sind noch keine Einträge vorhanden.",
		},
		i18n.LocalizationHint("Shown in the dialog of a picker, which has nothing to pick from."),
	)

	strSearchXEntries = i18n.MustVarString(
		"nago.picker.search_x_entries",
		i18n.Values{
			language.English: "Search {total} entries",
			language.German:  "{total} Einträge durchsuchen",
		},
		i18n.LocalizationHint("Supporting text of the quick filter in the dialog of a picker, as long as nothing is filtered. The quick filter is shown for more than ten entries only."),
	)

	strXOfYShown = i18n.MustVarString(
		"nago.picker.x_of_y_shown",
		i18n.Values{
			language.English: "{visible}/{total} shown",
			language.German:  "{visible}/{total} angezeigt",
		},
		i18n.LocalizationHint("Supporting text of the quick filter in the dialog of a picker, which tells how many of all entries match the filter, e.g. '3/42 shown'."),
	)

	strApplyX = i18n.MustVarString(
		"nago.picker.apply_x",
		i18n.Values{
			language.English: "Apply {count}",
			language.German:  "{count} übernehmen",
		},
		i18n.LocalizationHint("Title of the button in the dialog of a picker, which applies the selected entries, e.g. 'Apply 3'."),
	)
)
