// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uigroup

import (
	"fmt"
	"iter"
	"os"
	"slices"
	"strings"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/localization/rstring"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	uimembers "go.wdy.de/nago/application/user/ui/members"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/form"
	"go.wdy.de/nago/presentation/ui/list"
	"go.wdy.de/nago/presentation/ui/picker"
	"golang.org/x/text/language"
)

var (
	StrMasterData = i18n.MustString("nago.group.ui.master_data", i18n.Values{language.German: "Stammdaten", language.English: "Master data"})
	StrMembers    = i18n.MustString("nago.group.ui.members", i18n.Values{language.German: "Mitglieder", language.English: "Members"})

	StrMembersDesc = i18n.MustString("nago.group.ui.members_desc", i18n.Values{
		language.German:  "Die Mitglieder erben die Rollen der Gruppe. Änderungen werden sofort übernommen.",
		language.English: "The members inherit the roles of the group. Changes are applied immediately.",
	})

	StrProvisionedMembersHint = i18n.MustString("nago.group.ui.provisioned_members_hint", i18n.Values{
		language.German:  "Die Mitglieder werden über den Verzeichnisdienst verwaltet und lassen sich hier nicht ändern.",
		language.English: "The members are managed by the directory service and cannot be changed here.",
	})

	StrRolesDesc = i18n.MustString("nago.group.ui.roles_desc", i18n.Values{
		language.German:  "Alle Mitglieder der Gruppe erben die ausgewählten Rollen und damit deren Berechtigungen. Änderungen werden sofort übernommen.",
		language.English: "All members of the group inherit the selected roles and thus their permissions. Changes are applied immediately.",
	})

	StrNoRoles = i18n.MustString("nago.group.ui.no_roles", i18n.Values{language.German: "Der Gruppe sind keine Rollen zugeordnet.", language.English: "The group has no roles."})
)

// PageGroup shows a single group, which is given by the value "group": its master data, its members and its roles.
// Members and roles are applied immediately. The master data and the members of a group, which an external
// directory manages, are read-only, its roles are not.
func PageGroup(wnd core.Window, pages Pages, groups group.UseCases, users user.UseCases, findRoles role.FindAll) core.View {
	optGroup, err := groups.FindByID(wnd.Subject(), group.ID(wnd.Values()["group"]))
	if err != nil {
		return alert.BannerError(err)
	}

	if optGroup.IsNone() {
		return alert.BannerError(fmt.Errorf("group not found: %s: %w", wnd.Values()["group"], os.ErrNotExist))
	}

	grp := optGroup.Unwrap()

	stateName := core.AutoState[string](wnd).Init(func() string {
		return grp.Name
	})

	stateDesc := core.AutoState[string](wnd).Init(func() string {
		return grp.Description
	})

	return ui.VStack(
		ui.H1(grp.String()),
		form.Card(
			ui.If(grp.Provisioned, provisionedHint(StrProvisionedHint.Get(wnd))),
			ui.TextField(rstring.LabelIdentifier.Get(wnd), string(grp.ID)).
				FullWidth().
				Disabled(true),
			ui.TextField(rstring.LabelName.Get(wnd), stateName.Get()).
				FullWidth().
				Disabled(grp.Provisioned).
				InputValue(stateName),
			ui.TextField(rstring.LabelDescription.Get(wnd), stateDesc.Get()).
				FullWidth().
				Lines(3).
				Disabled(grp.Provisioned).
				InputValue(stateDesc),
		).Title(StrMasterData.Get(wnd)).Gap(ui.L8),
		ui.HStack(
			ui.SecondaryButton(func() {
				wnd.Navigation().Back()
			}).Title(rstring.ActionBack.Get(wnd)),
			ui.If(!grp.Provisioned, ui.PrimaryButton(func() {
				grp.Name = strings.TrimSpace(stateName.Get())
				grp.Description = stateDesc.Get()

				if grp.Name == "" {
					alert.ShowBannerError(wnd, std.NewLocalizedError(rstring.LabelName.Get(wnd), rstring.LabelValueMustNotBeEmpty.Get(wnd)))
					return
				}

				if err := groups.Update(wnd.Subject(), grp); err != nil {
					alert.ShowBannerError(wnd, err)
					return
				}

				wnd.Navigation().BackwardTo(pages.Groups, wnd.Values())
			}).Title(rstring.ActionSave.Get(wnd))),
		).FullWidth().Alignment(ui.Trailing).Gap(ui.L8),

		form.Card(
			ui.Text(StrMembersDesc.Get(wnd)),
			uimembers.Editor(wnd, uimembers.Options{
				ID: "nago.group.members." + string(grp.ID),
				List: func() iter.Seq2[user.ID, error] {
					return users.ListGroupMembers(wnd.Subject(), grp.ID)
				},
				Add: func(uids []user.ID) error {
					return users.AddGroupMembers(wnd.Subject(), grp.ID, uids)
				},
				Remove: func(uids []user.ID) error {
					return users.RemoveGroupMembers(wnd.Subject(), grp.ID, uids)
				},
				ReadOnly:     grp.Provisioned,
				ReadOnlyHint: StrProvisionedMembersHint.Get(wnd),
			}.WithUsers(wnd, users)),
		).Title(StrMembers.Get(wnd)).Gap(ui.L8),

		form.Card(
			viewRoles(wnd, grp, users, findRoles),
		).Title(rstring.LabelRoles.Get(wnd)).Gap(ui.L8),
	).Alignment(ui.Leading).
		Gap(ui.L16).
		Frame(ui.Frame{}.Larger())
}

// viewRoles offers the roles, which the members of the group inherit. They belong to nago, thus they are editable
// for a provisioned group as well.
func viewRoles(wnd core.Window, grp group.Group, users user.UseCases, findRoles role.FindAll) core.View {
	var allRoles []role.Role
	for r, err := range findRoles(wnd.Subject()) {
		if err != nil {
			return alert.BannerError(err)
		}

		allRoles = append(allRoles, r)
	}

	slices.SortFunc(allRoles, func(a, b role.Role) int {
		return strings.Compare(a.Name, b.Name)
	})

	// the picker compares deeply, thus the selection must consist of the very same values
	selectedRoles := func() ([]role.Role, error) {
		var rids []role.ID
		for rid, err := range users.ListGroupRoles(wnd.Subject(), grp.ID) {
			if err != nil {
				return nil, err
			}

			rids = append(rids, rid)
		}

		var res []role.Role
		for _, r := range allRoles {
			if slices.Contains(rids, r.ID) {
				res = append(res, r)
			}
		}

		return res, nil
	}

	current, err := selectedRoles()
	if err != nil {
		return alert.BannerError(err)
	}

	stateRoles := core.StateOf[[]role.Role](wnd, "nago.group.roles."+string(grp.ID)).Init(func() []role.Role {
		return current
	})

	stateRoles.Observe(func(newValue []role.Role) {
		rids := make([]role.ID, 0, len(newValue))
		for _, r := range newValue {
			rids = append(rids, r.ID)
		}

		if err := users.UpdateGroupRoles(wnd.Subject(), grp.ID, rids); err != nil {
			alert.ShowBannerError(wnd, err)
			stateRoles.Set(current)
		}
	})

	var rows []core.View
	for _, r := range current {
		rows = append(rows, list.Entry().
			Leading(ui.ImageIcon(icons.UserSettings)).
			Headline(r.Name).
			SupportingText(r.Description))
	}

	if len(rows) == 0 {
		rows = append(rows, list.Entry().Headline(StrNoRoles.Get(wnd)))
	}

	return ui.VStack(
		ui.Text(StrRolesDesc.Get(wnd)),
		picker.Picker[role.Role](rstring.LabelRoles.Get(wnd), allRoles, stateRoles).
			Title(rstring.LabelRoles.Get(wnd)).
			Stringer(func(r role.Role) string {
				return r.Name
			}).
			MultiSelect(true).
			Disabled(!wnd.Subject().HasPermission(user.PermUpdateOtherRoles)).
			FullWidth(),
		list.List(rows...).FullWidth(),
	).Alignment(ui.Leading).Gap(ui.L8).FullWidth()
}

func provisionedHint(text string) core.View {
	return ui.HStack(
		ui.ImageIcon(icons.InfoCircle),
		ui.Text(text),
	).Gap(ui.L8).Alignment(ui.Leading)
}
