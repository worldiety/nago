// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package theme

import (
	"github.com/worldiety/enum"
	"go.wdy.de/nago/application/image"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

var _ = enum.Variant[settings.GlobalSettings, Settings](
	enum.Rename[Settings]("nago.theme.settings"),
)

type Colors struct {
	Dark  ui.Colors
	Light ui.Colors
}

type Settings struct {
	_ any `title:"Theme" description:"Theme und Einstellungen der Corporate Identity."`

	PageLogoLight   image.ID `json:"pageLogoLight" section:"Seitenlogo" label:"Seitenlogo Light-Mode"`
	PageLogoDark    image.ID `json:"pageLogoDark" section:"Seitenlogo" label:"Seitenlogo Dark-Mode"`
	PageLogoAltText string   `json:"pageLogoAltText" section:"Seitenlogo" label:"Seitenlogo Alt-Text" supportingText:"Alternativtext für das Seitenlogo"`

	AppIconLight   image.ID `json:"appIconLight" section:"App Icon" label:"App Icon Light-Mode"`
	AppIconDark    image.ID `json:"appIconDark" section:"App Icon" label:"App Icon Dark-Mode"`
	AppIconAltText string   `json:"appIconAltText" section:"App Icon" label:"App Icon Alt-Text" supportingText:"Alternativtext für das App Icon"`

	Impress                   string `json:"impress" section:"Rechtliches" label:"Impressum" supportingText:"Link zum Impressum. Dies muss entweder ein absoluter externer Link sein beginnend mit https:// oder eine interne Navigationsroute wie page/impressum."`
	PrivacyPolicy             string `json:"privacyPolicy" section:"Rechtliches" label:"Datenschutz" supportingText:"Link zur Datenschutzerklärung. Dies muss entweder ein absoluter externer Link sein beginnend mit https:// oder eine interne Navigationsroute wie page/datenschutz."`
	GeneralTermsAndConditions string `json:"generalTermsAndConditions" section:"Rechtliches" label:"AGB" supportingText:"Link zur AGB. Dies muss entweder ein absoluter externer Link sein beginnend mit https:// oder eine interne Navigationsroute wie page/agb."`
	TermsOfUse                string `json:"termsOfUse" section:"Rechtliches" label:"Nutzungsbedingungen" supportingText:"Link zu den Nutzungsbedingungen. Nutzungsbedingungen regeln Handlungspflichten ohne Vertragsbeziehung, im Gegensatz zur AGB. Dies muss entweder ein absoluter externer Link sein beginnend mit https:// oder eine interne Navigationsroute wie page/nutzungsbedingungen."`
	ProviderName              string `json:"providerName" section:"Rechtliches" label:"Anbieter" supportingText:"Name des Anbieters der rechtlich für die Inhalte verantwortlich ist."`
	APIContact                string `json:"apiContact" section:"Rechtliches" label:"API Kontakt" supportingText:"Wenn eine API bereitgestellt wird, sollte hier die Mail-Adresse eines technischen Ansprechpartners genannt werden."`
	APIPage                   string `json:"apiPage" section:"Rechtliches" label:"API Webseite" supportingText:"Wenn eine API bereitgestellt wird, sollte hier die Web-Adresse mit weiteren technischen Details angezeigt werden."`

	Slogan string `json:"slogan" section:"Sonstiges" label:"Slogan" supportingText:"Slogan oder Mission des Anbieters."`

	// Colors are edited with [UpdateCustomization], e.g. on the colors page of cfgtheme, and not in the generic
	// settings form, because the form would not keep them consistent with the Customization.
	Colors Colors `json:"colors" visible:"false"`
	// Customization keeps the choice of the user, from which Colors have been calculated. It is invalid, if the colors
	// have been set directly, see [UpdateColors].
	Customization Customization `json:"customization" visible:"false"`
	Fonts         core.Fonts    `json:"fonts"`
}

func (s Settings) GlobalSettings() bool {
	return true
}
