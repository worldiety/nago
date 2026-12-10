// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uiuser

import (
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui/alert"
)

// AccountSectionID identifies a section of the account view, AccountEntryID an entry of a section. They are the ids
// of the sections of the profile page as well, see SectionID.
type AccountSectionID = SectionID
type AccountEntryID = EntryID

const (
	SectionAccount  AccountSectionID = "nago-account"  // „Konto“: EntryProfile, EntryTheme
	SectionSettings AccountSectionID = "nago-settings" // „Einstellungen“: EntryAdminCenter, if admin.HasEntries

	EntryProfile     AccountEntryID = "nago-account-profile"
	EntryTheme       AccountEntryID = "nago-account-theme"
	EntryAdminCenter AccountEntryID = "nago-settings-admin-center"
)

// AccountSectionModel is a section of the account view as data, the same as a section of the profile page, see
// Section. The ID becomes the id of the rendered section.
type AccountSectionModel = Section

// AccountEntryModel is an entry of a section, e.g. an AccountAction or a ui.ToggleField, see Entry.
type AccountEntryModel = Entry

// AccountSections changes the sections of the account view of wnd. It receives nago's sections in their order, or
// what the AccountSections registered before returned, and returns the sections to show. A section without entries
// is not shown. Avatar, name, sign-out and legal texts are not part of the sections and stay. It runs on every
// render of the view, thus keep it cheap.
type AccountSections func(wnd core.Window, sections []AccountSectionModel) []AccountSectionModel

// InsertAccountSection returns sections with s after the section after and after the sections which follow it up to
// the next of nago's sections, so that several sections inserted after the same anchor keep the order of insertion.
// If there is no such section, s comes last. It is InsertSection.
func InsertAccountSection(sections []AccountSectionModel, after AccountSectionID, s AccountSectionModel) []AccountSectionModel {
	return InsertSection(sections, after, s)
}

// RemoveAccountEntry returns sections without the entry id; a section left without entries is not shown. It is
// RemoveEntry.
func RemoveAccountEntry(sections []AccountSectionModel, id AccountEntryID) []AccountSectionModel {
	return RemoveEntry(sections, id)
}

// AccountDialog is the dialog „Nutzerkonto“ with the AccountView of wnd, as nago's scaffold shows it, or nil while
// presented is false. It is always closeable (alert.Closeable comes first, opts cannot remove it); opts place it,
// e.g. alert.Alignment. An application with its own frame shows the same dialog.
func AccountDialog(wnd core.Window, presented *core.State[bool], opts ...alert.Option) core.View {
	if !presented.Get() {
		return nil
	}

	return alert.Dialog("Nutzerkonto", AccountView(wnd), presented, append([]alert.Option{alert.Closeable()}, opts...)...)
}
