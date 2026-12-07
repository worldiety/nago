// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uirole_test

import (
	"slices"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// The page of a role lists the users, who inherit the role by a group, together with the group, and the group
// itself as assigned.
func TestRolePageListsInheritingUsers(t *testing.T) {
	app, cfg, admin := newAdminApp(t)
	users := std.Must(cfg.UserManagement()).UseCases
	groups := std.Must(cfg.GroupManagement()).UseCases
	roles := std.Must(cfg.RoleManagement()).UseCases
	su := user.SU()

	rid := std.Must(roles.Create(su, role.Role{ID: "sales", Name: "Vertrieb"}))
	gid := std.Must(groups.Create(su, group.Group{Name: "Team Nord", Description: "Vertriebsteam Nord"}))
	anna := std.Must(users.Create(su, user.ShortRegistrationUser{Firstname: "Anna", Lastname: "Muster", Email: "anna@example.com"}))

	if err := users.AddGroupMembers(su, gid, []user.ID{anna.ID}); err != nil {
		t.Fatal(err)
	}

	if err := users.UpdateRoleGroups(su, rid, []group.ID{gid}); err != nil {
		t.Fatal(err)
	}

	w := app.Open(t, admin, "admin/iam/roles/role", nagotest.Values(core.Values{"role": string(rid)}))
	w.Find(nagotest.Text("Vertriebsteam Nord")).Exactly(1)
	w.Find(nagotest.Text("1 Nutzer erbt diese Rolle über Gruppen")).Exactly(1)
	w.Find(nagotest.Text("Anna Muster (über Team Nord)")).Exactly(1)

	// the inheritance is no direct membership
	w.Find(nagotest.Text("Keine Mitglieder vorhanden.")).Exactly(1)
}

// The page of a system role assigns members directly, although its permissions are read-only.
func TestRolePageAddsMembersToSystemRole(t *testing.T) {
	app, cfg, admin := newAdminApp(t)
	users := std.Must(cfg.UserManagement()).UseCases
	su := user.SU()

	if err := cfg.DeclareSystemRole(role.Role{ID: "nago.test.system", Name: "Systemtest"}, role.PermFindAll); err != nil {
		t.Fatal(err)
	}

	anna := std.Must(users.Create(su, user.ShortRegistrationUser{Firstname: "Anna", Lastname: "Muster", Email: "anna@example.com"}))

	w := app.Open(t, admin, "admin/iam/roles/role", nagotest.Values(core.Values{"role": "nago.test.system"}))
	w.Click(w.Find(nagotest.Label("Mitglieder hinzufügen")))
	w.Type(checkboxOf(w, "Anna Muster"), "true")
	w.Click(w.Find(nagotest.Label("1 übernehmen")))

	var got []user.ID
	for uid, err := range users.ListRoleMembers(su, "nago.test.system") {
		if err != nil {
			t.Fatal(err)
		}

		got = append(got, uid)
	}

	if !slices.Equal(got, []user.ID{anna.ID}) {
		t.Fatalf("expected anna as member, got %v", got)
	}

	w.Find(nagotest.Text("anna@example.com")).Exactly(1)
}

// checkboxOf selects the checkbox in the row of a picker, which shows the given text.
func checkboxOf(w *nagotest.Window, text string) nagotest.Selection {
	rows := w.FindAll(nagotest.And(
		nagotest.Type[*proto.Stack](),
		nagotest.Containing(nagotest.Text(text)),
		nagotest.Containing(nagotest.Type[*proto.Checkbox]()),
	))

	// in document order the ancestors come first, thus the last one is the row itself
	return rows.At(rows.Len() - 1).Find(nagotest.Type[*proto.Checkbox]())
}

// newAdminApp starts the standard systems and returns an administrator with all permissions, logged in like in a
// browser.
func newAdminApp(t *testing.T) (*nagotest.App, *application.Configurator, auth.Subject) {
	t.Helper()
	return newAdminAppWith(t, nil)
}

// newAdminAppWith is newAdminApp, which additionally configures the application by more before the administrator
// is created, so that the administrator has their permissions, too.
func newAdminAppWith(t *testing.T, more func(c *application.Configurator) error) (*nagotest.App, *application.Configurator, auth.Subject) {
	t.Helper()

	var cfg *application.Configurator
	app := nagotest.New(t, func(c *application.Configurator) {
		cfg = c
		c.SetApplicationID("de.worldiety.rolepagetest")
		if err := c.StandardSystems(); err != nil {
			t.Fatal(err)
		}

		if more != nil {
			if err := more(c); err != nil {
				t.Fatal(err)
			}
		}
	})

	users := std.Must(cfg.UserManagement()).UseCases
	admin, err := users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "Ada", Lastname: "Admin", Email: "ada.admin@example.com", Password: "Sup3r-Geheim!2026", PasswordRepeated: "Sup3r-Geheim!2026", Verified: true})
	if err != nil {
		t.Fatal(err)
	}

	var perms []permission.ID
	for perm := range permission.All() {
		perms = append(perms, perm.ID)
	}

	if err := users.UpdateOtherPermissions(user.SU(), admin.ID, perms); err != nil {
		t.Fatal(err)
	}

	return app, cfg, std.Must(users.SubjectFromUser(user.SU(), admin.ID)).Unwrap()
}
