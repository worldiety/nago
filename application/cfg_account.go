// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"slices"

	uiuser "go.wdy.de/nago/application/user/ui"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// AddAccountSections registers fn for the account view of every window: in nago's scaffold, in
// uiuser.AccountDialog and wherever uiuser.AccountView is built. Several registrations run in the order of
// registration, each on the result of the former.
func (c *Configurator) AddAccountSections(fn uiuser.AccountSections) *Configurator {
	if fn == nil {
		return c
	}

	c.mutex.Lock()
	first := len(c.accountSections) == 0
	c.accountSections = append(c.accountSections, fn)
	c.mutex.Unlock()

	if first {
		// one context value for all registrations, which runs those of the moment of the call
		c.AddContextValue(core.ContextValue("", uiuser.AccountSections(func(wnd core.Window, sections []uiuser.AccountSectionModel) []uiuser.AccountSectionModel {
			c.mutex.Lock()
			fns := slices.Clone(c.accountSections)
			c.mutex.Unlock()

			for _, fn := range fns {
				sections = fn(wnd, sections)
			}

			return sections
		})))
	}

	return c
}

// AddProfileSections registers fn for the profile page of every window (uiuser.ProfilePage at
// UserManagement.Pages.MyProfile): it may insert sections and entries, e.g. with uiuser.InsertSection and
// uiuser.InsertEntry, reorder or remove them. Several registrations run in the order of registration, each on the
// result of the former.
func (c *Configurator) AddProfileSections(fn uiuser.ProfileSections) *Configurator {
	if fn == nil {
		return c
	}

	c.mutex.Lock()
	first := len(c.profileSections) == 0
	c.profileSections = append(c.profileSections, fn)
	c.mutex.Unlock()

	if first {
		// one context value for all registrations, which runs those of the moment of the call
		c.AddContextValue(core.ContextValue("", uiuser.ProfileSections(func(wnd core.Window, sections []uiuser.Section) []uiuser.Section {
			c.mutex.Lock()
			fns := slices.Clone(c.profileSections)
			c.mutex.Unlock()

			for _, fn := range fns {
				sections = fn(wnd, sections)
			}

			return sections
		})))
	}

	return c
}

// SetProfileWidth sets the width of the profile page, at most the width of the window, e.g. for wide sections of
// AddProfileSections. Without it, the page is ui.L560 wide; an empty width restores that.
func (c *Configurator) SetProfileWidth(width ui.Length) *Configurator {
	return c.AddContextValue(core.ContextValue("", uiuser.ProfileWidth(width)))
}
