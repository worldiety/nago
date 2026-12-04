// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package filepreview

import (
	"github.com/worldiety/i18n"
	"golang.org/x/text/language"
)

var (
	strNoPreviewDesc = i18n.MustString(
		"nago.filepreview.no_preview_desc",
		i18n.Values{
			language.English: "No preview can be displayed for this file. Download it to view it in a suitable application.",
			language.German:  "Für diese Datei kann keine Vorschau angezeigt werden. Laden Sie die Datei herunter, um sie in einer passenden Anwendung anzuzeigen.",
		},
	)

	strDownload = i18n.MustString(
		"nago.filepreview.download",
		i18n.Values{
			language.English: "Download",
			language.German:  "Herunterladen",
		},
	)

	strClose = i18n.MustString(
		"nago.filepreview.close",
		i18n.Values{
			language.English: "Close preview",
			language.German:  "Vorschau schließen",
		},
	)

	strOpenX = i18n.MustVarString(
		"nago.filepreview.open_x",
		i18n.Values{
			language.English: "Open preview of {name}",
			language.German:  "Vorschau von {name} öffnen",
		},
		i18n.LocalizationHint("Accessibility label of a small picture or a chip of a file, which opens a large preview of the file. {name} is the file name, e.g. 'offer.pdf'."),
	)
)
