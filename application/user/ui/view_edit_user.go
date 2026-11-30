// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uiuser

import (
	"slices"
	"strings"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/xslices"
	"go.wdy.de/nago/pkg/xstrings"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/form"
	"go.wdy.de/nago/presentation/ui/list"
	"go.wdy.de/nago/presentation/ui/picker"
	"go.wdy.de/nago/presentation/ui/tabs"
)

const (
	strDirectory              = "Verzeichnisdienst"
	strProvisionedHint        = "Wird über den Verzeichnisdienst verwaltet."
	strProvisionedAccountHint = "Dieses Konto wird über den Verzeichnisdienst verwaltet. Name, E-Mail-Adresse und Status lassen sich nur dort ändern."
)

func ViewEditUser(wnd core.Window, ucUsers user.UseCases, ucGroups group.UseCases, ucRoles role.UseCases, ucPermissions permission.UseCases, usr *core.State[UserModel]) ui.DecoredView {
	editContact := core.AutoState[contactViewModel](wnd).Init(func() contactViewModel {
		return newContactViewModel(string(usr.Get().Email), usr.Get().Contact)
	}).Observe(func(c contactViewModel) {
		u := usr.Get()
		u.Contact = c.IntoContact(wnd)
		usr.Set(u)
		usr.Notify()
	})

	pageIdx := core.AutoState[int](wnd)
	return ui.VStack(
		ui.If(usr.Get().Provisioned, alert.Banner(strDirectory, strProvisionedAccountHint).Intent(alert.IntentOk).Frame(ui.Frame{}.FullWidth())),
		viewDeletionMark(wnd, ucUsers, usr),
		tabs.Tabs(
			tabs.Page("Kontakt", func() core.View {
				return ui.VStack(
					ui.If(usr.Get().IntoUser().SSO(), ui.Text(StrSSOUserCannotEditProfile.Get(wnd))),
					ui.If(!usr.Get().IntoUser().SSO(), viewContact(wnd, usr, editContact)),
				).FullWidth()
			}).Icon(icons.AddressBook),
			tabs.Page("Rollen", func() core.View {
				return viewRoles(wnd, ucUsers, ucGroups, ucRoles, usr)
			}).Icon(icons.UserSettings),
			tabs.Page("Gruppen", func() core.View {
				return viewGroups(wnd, ucGroups, usr)
			}).Icon(icons.UsersGroup),
			tabs.Page("Berechtigungen", func() core.View {
				return viewPermissions(wnd, usr)
			}).Icon(icons.Shield),
			tabs.Page("Ressourcen", func() core.View {
				return ui.Text("TODO")
			}).Icon(icons.Shield).Disabled(true),
			tabs.Page("Zustimmungen", func() core.View {
				return viewConsents(wnd, ucUsers, usr)
			}).Icon(icons.Bookmark),
			tabs.Page("Lizenzen", func() core.View {
				return ui.Text("todo")
			}).Icon(icons.Book).Disabled(true),
			tabs.Page("Sonstiges", func() core.View {
				return viewEtc(wnd, ucUsers, usr)
			}).Icon(icons.UserSettings),
		).InputValue(pageIdx).Frame(ui.Frame{}.FullWidth()),
	).FullWidth().Alignment(ui.Leading)
}

func viewRoles(wnd core.Window, ucUsers user.UseCases, ucGroups group.UseCases, ucRoles role.UseCases, usr *core.State[UserModel]) core.View {
	type viewModelRoles struct {
		Roles []role.ID `label:"Rollen" source:"nago.roles"`
	}

	editRoles := core.AutoState[viewModelRoles](wnd).Init(func() viewModelRoles {
		return viewModelRoles{
			Roles: usr.Get().Roles,
		}
	}).Observe(func(c viewModelRoles) {
		u := usr.Get()
		u.Roles = c.Roles
		usr.Set(u)
		usr.Notify()
	})

	var rolesView []core.View
	for _, id := range usr.Get().Roles {
		var permsViewInRole []core.View
		optRole, err := ucRoles.FindByID(wnd.Subject(), id)
		if err != nil {
			return alert.BannerError(err)
		}

		if optRole.IsZero() {
			// ignore stale ref
			continue
		}

		r := optRole.Unwrap()
		perms, err := xslices.Collect2(ucRoles.ListPermissions(wnd.Subject(), r.ID))
		if err != nil {
			return alert.BannerError(err)
		}

		for _, pid := range perms {
			if perm, ok := permission.Find(pid); ok {
				title := wnd.Subject().Bundle().Resolve(perm.Name)
				desc := wnd.Subject().Bundle().Resolve(perm.Description)
				permsViewInRole = append(permsViewInRole, list.Entry().Leading(ui.ImageIcon(icons.Shield)).Headline(title).SupportingText(desc))
			}
		}

		rolesView = append(rolesView, list.List(permsViewInRole...).Caption(ui.Text(r.Name)))
	}

	return ui.VStack(
		form.Auto(form.AutoOptions{Window: wnd}, editRoles).Frame(ui.Frame{Width: ui.Full}),
		viewInheritedRoles(wnd, ucUsers, ucGroups, ucRoles, usr.Get().ID),
		ui.If(len(rolesView) > 0, ui.Text("Die selektierten Rollen vererben die folgenden Berechtigungen.")),
		ui.If(len(rolesView) == 0, ui.Text("Es sind keine Rollen ausgewählt, durch die Berechtigungen vererbt werden.")),
	).Append(rolesView...).FullWidth().Alignment(ui.Leading).Gap(ui.L32)
}

// viewInheritedRoles lists the roles, which the user inherits by its groups, read-only. They are changed by the
// group memberships or by the roles of the groups.
func viewInheritedRoles(wnd core.Window, ucUsers user.UseCases, ucGroups group.UseCases, ucRoles role.UseCases, uid user.ID) core.View {
	type inherited struct {
		role   role.Role
		groups []string
	}

	var order []role.ID
	byRole := map[role.ID]*inherited{}
	for m, err := range ucUsers.ListInheritedRoles(wnd.Subject(), uid) {
		if err != nil {
			return alert.BannerError(err)
		}

		entry, ok := byRole[m.Role]
		if !ok {
			optRole, err := ucRoles.FindByID(wnd.Subject(), m.Role)
			if err != nil {
				return alert.BannerError(err)
			}

			if optRole.IsNone() {
				// ignore stale ref
				continue
			}

			entry = &inherited{role: optRole.Unwrap()}
			byRole[m.Role] = entry
			order = append(order, m.Role)
		}

		name := string(m.Via)
		optGroup, err := ucGroups.FindByID(wnd.Subject(), m.Via)
		if err != nil {
			return alert.BannerError(err)
		}

		if optGroup.IsSome() {
			name = optGroup.Unwrap().String()
		}

		if !slices.Contains(entry.groups, name) {
			entry.groups = append(entry.groups, name)
		}
	}

	slices.SortFunc(order, func(a, b role.ID) int {
		return xstrings.CompareIgnoreCase(byRole[a].role.Name, byRole[b].role.Name)
	})

	var rows []core.View
	for _, rid := range order {
		entry := byRole[rid]
		rows = append(rows, list.Entry().
			Leading(ui.ImageIcon(icons.UsersGroup)).
			Headline(entry.role.Name+" (über "+strings.Join(entry.groups, ", ")+")").
			SupportingText(entry.role.Description))
	}

	if len(rows) == 0 {
		rows = append(rows, list.Entry().Headline("Es werden keine Rollen über Gruppen geerbt."))
	}

	return list.List(rows...).
		Caption(ui.Text("Über Gruppen geerbte Rollen")).
		Footer(ui.Text("Geerbte Rollen ändern sich mit den Gruppenmitgliedschaften und den Rollen der Gruppen.")).
		FullWidth()
}

// viewGroups offers the groups, which are not provisioned. The memberships in provisioned groups belong to the
// external directory, thus they are shown read-only and kept by [user.UpdateOtherGroups].
func viewGroups(wnd core.Window, ucGroups group.UseCases, usr *core.State[UserModel]) core.View {
	var localGroups []group.Group
	var provisioned []group.Group
	for grp, err := range ucGroups.FindAll(wnd.Subject()) {
		if err != nil {
			return alert.BannerError(err)
		}

		switch {
		case !grp.Provisioned:
			localGroups = append(localGroups, grp)
		case slices.Contains(usr.Get().Groups, grp.ID):
			provisioned = append(provisioned, grp)
		}
	}

	byName := func(a, b group.Group) int {
		return xstrings.CompareIgnoreCase(a.String(), b.String())
	}

	slices.SortFunc(localGroups, byName)
	slices.SortFunc(provisioned, byName)

	provisionedIDs := make([]group.ID, 0, len(provisioned))
	for _, grp := range provisioned {
		provisionedIDs = append(provisionedIDs, grp.ID)
	}

	// the picker compares deeply, thus the selection must consist of the very same values
	editGroups := core.AutoState[[]group.Group](wnd).Init(func() []group.Group {
		var tmp []group.Group
		for _, grp := range localGroups {
			if slices.Contains(usr.Get().Groups, grp.ID) {
				tmp = append(tmp, grp)
			}
		}

		return tmp
	}).Observe(func(selected []group.Group) {
		ids := slices.Clone(provisionedIDs)
		for _, grp := range selected {
			ids = append(ids, grp.ID)
		}

		u := usr.Get()
		u.Groups = ids
		usr.Set(u)
		usr.Notify()
	})

	var groupsView []core.View
	for _, grp := range localGroups {
		if !slices.Contains(usr.Get().Groups, grp.ID) {
			continue
		}

		groupsView = append(groupsView, list.Entry().Leading(ui.ImageIcon(icons.UsersGroup)).Headline(grp.Name).SupportingText(grp.Description))
	}

	if len(groupsView) == 0 {
		groupsView = append(groupsView, list.Entry().Headline("Keine Gruppenmitgliedschaften vorhanden."))
	}

	var provisionedView []core.View
	for _, grp := range provisioned {
		provisionedView = append(provisionedView, list.Entry().Leading(ui.ImageIcon(icons.Lock)).Headline(grp.Name).SupportingText(grp.Description))
	}

	return ui.VStack(
		picker.Picker[group.Group]("Gruppen", localGroups, editGroups).
			Title("Gruppen").
			Stringer(func(grp group.Group) string {
				return grp.String()
			}).
			MultiSelect(true).
			FullWidth(),
		list.List(groupsView...).Caption(ui.Text("Mitgliedschaften")).FullWidth(),
		ui.If(len(provisionedView) > 0,
			list.List(provisionedView...).
				Caption(ui.Text("Mitgliedschaften über den Verzeichnisdienst")).
				Footer(ui.Text(strProvisionedHint)).
				FullWidth(),
		),
	).FullWidth().Alignment(ui.Leading).Gap(ui.L32)
}

func viewContact(wnd core.Window, usrState *core.State[UserModel], usr *core.State[contactViewModel]) core.View {
	if usrState.Get().Provisioned && !usrState.Get().IntoUser().SSO() {
		return viewProvisionedContact(wnd, usr)
	}

	return form.Auto(form.AutoOptions{Window: wnd, ViewOnly: usrState.Get().IntoUser().SSO()}, usr).Frame(ui.Frame{Width: ui.Full})
}

// viewProvisionedContact shows the name and the mail address read-only, because the external directory owns them.
// The form cannot disable single fields, thus it leaves them out and they are shown before.
func viewProvisionedContact(wnd core.Window, usr *core.State[contactViewModel]) core.View {
	c := usr.Get()
	return ui.VStack(
		ui.TextField("Vorname", c.Firstname).Disabled(true).FullWidth(),
		ui.TextField("Nachname", c.Lastname).Disabled(true).FullWidth(),
		ui.TextField("E-Mail Adresse", c.EMail).Disabled(true).SupportingText(strProvisionedHint).FullWidth(),
		form.Auto(form.AutoOptions{Window: wnd, IgnoreFields: []string{"Firstname", "Lastname", "EMail"}}, usr).Frame(ui.Frame{Width: ui.Full}),
	).FullWidth().Alignment(ui.Leading).Gap(ui.L16)
}

func viewPermissions(wnd core.Window, usr *core.State[UserModel]) core.View {
	type viewModelPerms struct {
		Perms []permission.ID `label:"Berechtigungen" source:"nago.permissions"`
	}

	editPerms := core.AutoState[viewModelPerms](wnd).Init(func() viewModelPerms {
		return viewModelPerms{
			Perms: usr.Get().GlobalPermissions,
		}
	}).Observe(func(c viewModelPerms) {
		u := usr.Get()
		u.GlobalPermissions = c.Perms
		usr.Set(u)
		usr.Notify()
	})

	var permsView []core.View
	for _, id := range usr.Get().GlobalPermissions {
		perm, ok := permission.Find(id)
		if !ok {
			// stale ref
			continue
		}

		permsView = append(permsView, list.Entry().Leading(ui.ImageIcon(icons.Shield)).Headline(perm.Name).SupportingText(perm.Description))
	}

	if len(permsView) == 0 {
		msg := "Keine einzeln vergebenen Berechtigungen vorhanden."
		if len(usr.Get().Roles) > 0 {
			msg += " Es gibt noch weitere Berechtigungen, die durch Rollen vererbt wurden."
		}
		permsView = append(permsView, list.Entry().Headline(msg))
	}

	return ui.VStack(
		ui.Text("Die hier einzeln ausgewählten Berechtigungen gelten nur für dieses Konto. Grundsätzlich ist es empfehlenswert Berechtigungen als Rolle zu modellieren, anstatt diese einzeln zu vergeben."),
		form.Auto(form.AutoOptions{Window: wnd}, editPerms).Frame(ui.Frame{Width: ui.Full}),
		ui.If(len(permsView) > 0 && len(usr.Get().Roles) > 0, ui.Text("Es gibt noch weitere Berechtigungen, die durch Rollen vererbt wurden.")),
	).Append(list.List(permsView...).Caption(ui.Text("Einzelberechtigungen")).FullWidth()).FullWidth().Alignment(ui.Leading).Gap(ui.L32)

}

func viewConsents(wnd core.Window, ucUser user.UseCases, usr *core.State[UserModel]) core.View {

	return ui.VStack(
		ui.Text("Die Änderungen an den Zustimmungen werden sofort angewendet und können nicht durch 'Abbrechen' rückgängig gemacht werden."),
		actionCard(wnd, nil, usr.Get().ID, ucUser.FindByID, ucUser.Consent),
	).FullWidth().Alignment(ui.Leading).Gap(ui.L32)
}
