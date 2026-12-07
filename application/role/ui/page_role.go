// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uirole

import (
	"fmt"
	"os"
	"slices"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/localization/rstring"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/form"
	"go.wdy.de/nago/presentation/ui/picker"
)

// PageRole shows a single role, which is given by the value "role": its master data and permissions, which are saved
// together, as well as its members and groups, which are applied immediately.
func PageRole(wnd core.Window, pages Pages, uc role.UseCases, users user.UseCases, findGroups group.FindAll) core.View {
	optRole, err := uc.FindByID(wnd.Subject(), role.ID(wnd.Values()["role"]))
	if err != nil {
		return alert.BannerError(err)
	}

	if optRole.IsNone() {
		return alert.BannerError(fmt.Errorf("role not found: %s: %w", wnd.Values()["role"], os.ErrNotExist))
	}

	uRole := optRole.Unwrap()

	stateName := core.AutoState[string](wnd).Init(func() string {
		return uRole.Name
	})

	stateDesc := core.AutoState[string](wnd).Init(func() string {
		return uRole.Description
	})

	statePerms := core.AutoState[[]permission.Permission](wnd).Init(func() []permission.Permission {
		var tmp []permission.Permission

		for pid, err := range uc.ListPermissions(wnd.Subject(), uRole.ID) {
			if err != nil {
				alert.ShowBannerError(wnd, err)
				return nil
			}

			if perm, ok := permission.Find(pid); ok {
				tmp = append(tmp, perm)
			}
		}

		return tmp
	})

	// A managed role belongs to its module entirely (see [role.Role.Managed]): its master data is shown read-only,
	// without the permission picker, which would always be empty, and without a save button, which every use case
	// would refuse. Its members are assigned below as for any other role.
	managed := uRole.IsManaged()

	var permPicker core.View
	if !managed {
		permPicker = picker.Picker[permission.Permission](rstring.LabelPermission.Get(wnd), slices.Collect(permission.All()), statePerms).
			MultiSelect(true).
			Disabled(uRole.IsSystem()).
			FullWidth()
	}

	var saveButton core.View
	if !managed {
		saveButton = ui.PrimaryButton(func() {
			uRole.Name = stateName.Get()
			uRole.Description = stateDesc.Get()

			if err := uc.Update(wnd.Subject(), uRole); err != nil {
				alert.ShowBannerError(wnd, err)
				return
			}

			// A system role owns its permissions; only name and description are editable here, so the
			// call is skipped rather than issued and refused.
			if !uRole.IsSystem() {
				var pids []permission.ID
				for _, perm := range statePerms.Get() {
					pids = append(pids, perm.ID)
				}
				if err := uc.UpdatePermissions(wnd.Subject(), uRole.ID, pids); err != nil {
					alert.ShowBannerError(wnd, err)
					return
				}
			}

			wnd.Navigation().BackwardTo(pages.Roles, wnd.Values())
		}).Title(rstring.ActionSave.Get(wnd))
	}

	return ui.VStack(
		ui.H1(uRole.Name),
		systemRoleHint(wnd, uRole),
		managedRoleHint(wnd, uRole),
		form.Card(
			ui.TextField(rstring.LabelIdentifier.Get(wnd), string(uRole.ID)).
				FullWidth().
				Disabled(true),
			ui.TextField(rstring.LabelName.Get(wnd), stateName.Get()).
				FullWidth().
				Disabled(managed).
				InputValue(stateName),
			ui.TextField(rstring.LabelDescription.Get(wnd), stateDesc.Get()).
				FullWidth().
				Lines(3).
				Disabled(managed).
				InputValue(stateDesc),
			permPicker,
		).Title(StrMasterData.Get(wnd)).Gap(ui.L8),
		ui.HLine(),
		ui.HStack(
			ui.SecondaryButton(func() {
				wnd.Navigation().Back()
			}).Title(rstring.ActionBack.Get(wnd)),
			saveButton,
		).FullWidth().Alignment(ui.Trailing).Gap(ui.L8),
		viewRoleMembers(wnd, uRole.ID, users),
		viewRoleGroups(wnd, uRole.ID, users, findGroups),
	).Alignment(ui.Leading).
		Gap(ui.L16).
		Frame(ui.Frame{}.Larger())
}

// systemRoleHint explains why the permissions of this role cannot be edited. Without it the disabled picker
// looks like a defect rather than a decision.
func systemRoleHint(wnd core.Window, r role.Role) core.View {
	if !r.IsSystem() {
		return nil
	}

	return alert.Banner(role.StrLabelSystem.Get(wnd), StrSystemRoleHint.Get(wnd))
}

// managedRoleHint explains why a managed role offers neither editing nor permissions.
func managedRoleHint(wnd core.Window, r role.Role) core.View {
	if !r.IsManaged() {
		return nil
	}

	return alert.Banner(role.StrLabelManaged.Get(wnd), StrManagedRoleHint.Get(wnd))
}
