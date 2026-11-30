// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uirole

import (
	"iter"
	"slices"
	"strings"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	uimembers "go.wdy.de/nago/application/user/ui/members"
	"go.wdy.de/nago/pkg/xstrings"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/accordion"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/avatar"
	"go.wdy.de/nago/presentation/ui/form"
	"go.wdy.de/nago/presentation/ui/list"
	"go.wdy.de/nago/presentation/ui/picker"
	"golang.org/x/text/language"
)

var (
	StrMasterData = i18n.MustString("nago.role.ui.master_data", i18n.Values{language.German: "Stammdaten", language.English: "Master data"})

	StrMembers     = i18n.MustString("nago.role.ui.members", i18n.Values{language.German: "Mitglieder", language.English: "Members"})
	StrMembersDesc = i18n.MustString("nago.role.ui.members_desc", i18n.Values{
		language.German:  "Nutzer, denen die Rolle direkt zugewiesen ist. Änderungen werden sofort übernommen.",
		language.English: "Users, who have been assigned the role directly. Changes are applied immediately.",
	})

	StrGroups     = i18n.MustString("nago.role.ui.groups", i18n.Values{language.German: "Gruppen", language.English: "Groups"})
	StrGroupsDesc = i18n.MustString("nago.role.ui.groups_desc", i18n.Values{
		language.German:  "Alle Mitglieder der ausgewählten Gruppen erben diese Rolle. Änderungen werden sofort übernommen.",
		language.English: "All members of the selected groups inherit this role. Changes are applied immediately.",
	})
	StrNoGroups = i18n.MustString("nago.role.ui.no_groups", i18n.Values{language.German: "Die Rolle ist keiner Gruppe zugeordnet.", language.English: "The role is not assigned to any group."})

	StrXInheritingUsers = i18n.MustQuantityString("nago.role.ui.x_inheriting_users", i18n.QValues{
		language.German:  i18n.Quantities{One: "{amount} Nutzer erbt diese Rolle über Gruppen", Other: "{amount} Nutzer erben diese Rolle über Gruppen"},
		language.English: i18n.Quantities{One: "{amount} user inherits this role by groups", Other: "{amount} users inherit this role by groups"},
	})

	StrInheritedVia = i18n.MustVarString("nago.role.ui.inherited_via", i18n.Values{language.German: "{name} (über {groups})", language.English: "{name} (by {groups})"})
)

// viewRoleMembers shows the users, who have been assigned the role directly. Unlike the permissions, this is
// editable for a system role as well, because assigning it is the entire point of a system role.
func viewRoleMembers(wnd core.Window, rid role.ID, users user.UseCases) core.View {
	return form.Card(
		ui.Text(StrMembersDesc.Get(wnd)),
		uimembers.Editor(wnd, uimembers.Options{
			ID: "nago.role.members." + string(rid),
			List: func() iter.Seq2[user.ID, error] {
				return users.ListRoleMembers(wnd.Subject(), rid)
			},
			Add: func(uids []user.ID) error {
				return users.AddRoleMembers(wnd.Subject(), rid, uids)
			},
			Remove: func(uids []user.ID) error {
				return users.RemoveRoleMembers(wnd.Subject(), rid, uids)
			},
		}.WithUsers(wnd, users)),
	).Title(StrMembers.Get(wnd)).Gap(ui.L8)
}

// viewRoleGroups offers the groups, which have the role, and lists the users who inherit the role by them.
func viewRoleGroups(wnd core.Window, rid role.ID, users user.UseCases, findGroups group.FindAll) core.View {
	var allGroups []group.Group
	for grp, err := range findGroups(wnd.Subject()) {
		if err != nil {
			return alert.BannerError(err)
		}

		allGroups = append(allGroups, grp)
	}

	slices.SortFunc(allGroups, func(a, b group.Group) int {
		return xstrings.CompareIgnoreCase(a.String(), b.String())
	})

	groupByID := make(map[group.ID]group.Group, len(allGroups))
	for _, grp := range allGroups {
		groupByID[grp.ID] = grp
	}

	var gids []group.ID
	for gid, err := range users.ListRoleGroups(wnd.Subject(), rid) {
		if err != nil {
			return alert.BannerError(err)
		}

		gids = append(gids, gid)
	}

	// the picker compares deeply, thus the selection must consist of the very same values
	var current []group.Group
	for _, grp := range allGroups {
		if slices.Contains(gids, grp.ID) {
			current = append(current, grp)
		}
	}

	stateGroups := core.StateOf[[]group.Group](wnd, "nago.role.groups."+string(rid)).Init(func() []group.Group {
		return current
	})

	stateGroups.Observe(func(newValue []group.Group) {
		ids := make([]group.ID, 0, len(newValue))
		for _, grp := range newValue {
			ids = append(ids, grp.ID)
		}

		if err := users.UpdateRoleGroups(wnd.Subject(), rid, ids); err != nil {
			alert.ShowBannerError(wnd, err)
			stateGroups.Set(current)
		}
	})

	var rows []core.View
	for _, grp := range current {
		rows = append(rows, list.Entry().
			Leading(ui.ImageIcon(icons.UsersGroup)).
			Headline(grp.String()).
			SupportingText(grp.Description))
	}

	if len(rows) == 0 {
		rows = append(rows, list.Entry().Headline(StrNoGroups.Get(wnd)))
	}

	return form.Card(
		ui.Text(StrGroupsDesc.Get(wnd)),
		picker.Picker[group.Group](StrGroups.Get(wnd), allGroups, stateGroups).
			Title(StrGroups.Get(wnd)).
			Stringer(func(grp group.Group) string {
				return grp.String()
			}).
			MultiSelect(true).
			Disabled(!wnd.Subject().HasPermission(user.PermUpdateOtherRoles)).
			FullWidth(),
		list.List(rows...).FullWidth(),
		viewInheritingUsers(wnd, rid, users, groupByID),
	).Title(StrGroups.Get(wnd)).Gap(ui.L8)
}

// viewInheritingUsers lists the users, who inherit the role by its groups, read-only. They are changed by the
// members of the groups.
func viewInheritingUsers(wnd core.Window, rid role.ID, users user.UseCases, groupByID map[group.ID]group.Group) core.View {
	type inheriting struct {
		usr    user.User
		groups []string
	}

	var order []user.ID
	byUser := map[user.ID]*inheriting{}
	for m, err := range users.ListInheritedRoleMembers(wnd.Subject(), rid) {
		if err != nil {
			return alert.BannerError(err)
		}

		entry, ok := byUser[m.User]
		if !ok {
			optUsr, err := users.FindByID(wnd.Subject(), m.User)
			if err != nil {
				return alert.BannerError(err)
			}

			if optUsr.IsNone() {
				// a stale membership
				continue
			}

			entry = &inheriting{usr: optUsr.Unwrap()}
			byUser[m.User] = entry
			order = append(order, m.User)
		}

		name := string(m.Via)
		if grp, ok := groupByID[m.Via]; ok {
			name = grp.String()
		}

		if !slices.Contains(entry.groups, name) {
			entry.groups = append(entry.groups, name)
		}
	}

	slices.SortFunc(order, func(a, b user.ID) int {
		return xstrings.CompareIgnoreCase(displayName(byUser[a].usr), displayName(byUser[b].usr))
	})

	var rows []core.View
	for _, uid := range order {
		entry := byUser[uid]
		name := displayName(entry.usr)
		rows = append(rows, list.Entry().
			Leading(avatar.TextOrImage(name, entry.usr.Contact.Avatar)).
			Headline(StrInheritedVia.Get(wnd, i18n.String("name", name), i18n.String("groups", strings.Join(entry.groups, ", ")))).
			SupportingText(string(entry.usr.Email)))
	}

	header := ui.Text(StrXInheritingUsers.Get(wnd, float64(len(order)), i18n.Int("amount", len(order))))
	if len(rows) == 0 {
		return header
	}

	return accordion.Accordion(header, list.List(rows...).FullWidth(), nil).FullWidth()
}

// displayName returns the name of the user or its mail address, if it has no name.
func displayName(usr user.User) string {
	name := strings.TrimSpace(xstrings.Join2(" ", usr.Contact.Firstname, usr.Contact.Lastname))
	if name == "" {
		return string(usr.Email)
	}

	return name
}
