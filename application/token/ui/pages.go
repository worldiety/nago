// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uitoken

import (
	"go.wdy.de/nago/application/token"
	uiuser "go.wdy.de/nago/application/user/ui"
	"go.wdy.de/nago/presentation/core"
	flowbiteOutline "go.wdy.de/nago/presentation/icons/flowbite/outline"
	heroSolid "go.wdy.de/nago/presentation/icons/hero/solid"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/list"
)

const (
	// SectionMyTokens is the section „Access Tokens“ of the profile page with [EntryMyTokens].
	SectionMyTokens uiuser.SectionID = "nago-profile-tokens"
	// EntryMyTokens is the entry of the profile page, which opens [Pages.MyTokens].
	EntryMyTokens uiuser.EntryID = "nago-profile-my-tokens"
)

type Pages struct {
	Tokens   core.NavigationPath
	MyTokens core.NavigationPath
	// Authorize is the page, which a client opens in the browser to get a token of the user, see [PageAuthorize].
	Authorize core.NavigationPath
}

// ProfileSection is the section of the profile page, which leads to the tokens of the signed-in user at myTokens. It
// is false for a user without [token.PermCreateUserToken], who has no tokens to manage.
func ProfileSection(wnd core.Window, myTokens core.NavigationPath) (uiuser.Section, bool) {
	if !wnd.Subject().Valid() || !wnd.Subject().HasPermission(token.PermCreateUserToken) {
		return uiuser.Section{}, false
	}

	return uiuser.Section{
		ID:    SectionMyTokens,
		Title: "Access Tokens",
		Entries: []uiuser.Entry{{
			ID: EntryMyTokens,
			View: list.List(
				list.Entry().
					Headline("Access Tokens verwalten").
					SupportingText("Zugriffe von Anwendungen, Skripten und Werkzeugen in Ihrem Namen").
					Leading(ui.ImageIcon(flowbiteOutline.Code)).
					Trailing(ui.ImageIcon(heroSolid.ChevronRight)).
					Action(func() {
						wnd.Navigation().ForwardTo(myTokens, nil)
					}),
			).Frame(ui.Frame{}.FullWidth()),
		}},
	}, true
}
