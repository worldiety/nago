// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uiuser

import (
	"go.wdy.de/nago/application/consent"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// The sections and entries of nago on the profile page (ProfilePage).
const (
	// SectionProfile has no title and holds EntryProfileCard.
	SectionProfile SectionID = "nago-profile"
	// SectionProfileActions has no title and holds an entry for each consent, which is not required (see
	// EntryProfileConsent), and EntryProfilePassword, but none for a user of a single sign-on. Its entries stand in a
	// list, thus an entry of an application, which looks like nago's, is a list.Entry.
	SectionProfileActions SectionID = "nago-profile-actions"

	// EntryProfileCard shows avatar, name, contact and roles of the user and leads to the edit of the contact.
	EntryProfileCard EntryID = "nago-profile-card"
	// EntryProfilePassword opens the change of the password.
	EntryProfilePassword EntryID = "nago-profile-password"
)

// EntryProfileConsent returns the id of the entry of the consent with the id in SectionProfileActions.
func EntryProfileConsent(id consent.ID) EntryID {
	return EntryID(nagoPrefix + "profile-consent-" + string(id))
}

// ProfileSections changes the sections of the profile page of wnd. It receives nago's sections in their order, or what
// the ProfileSections registered before returned, and returns the sections to show. A section without entries is not
// shown; a section with a title is shown as a card with that title, one without as its entries. The heading of the
// page and the dialog of the password stay. It runs on every render of the page, thus keep it cheap.
type ProfileSections func(wnd core.Window, sections []Section) []Section

// ProfileWidth is the width of the profile page, at most the width of the window. Without it, the page is ui.L560
// wide. See application.Configurator.SetProfileWidth.
type ProfileWidth ui.Length
