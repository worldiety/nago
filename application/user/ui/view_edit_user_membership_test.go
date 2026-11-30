// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uiuser_test

import (
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/proto"
)

// The tab of the roles shows the roles, which the account inherits by its groups, apart from the roles assigned
// directly.
func TestUserDialogShowsInheritedRoles(t *testing.T) {
	app, cfg, admin := newAdminApp(t)
	users := std.Must(cfg.UserManagement()).UseCases
	groups := std.Must(cfg.GroupManagement()).UseCases
	roles := std.Must(cfg.RoleManagement()).UseCases
	su := user.SU()

	rid := std.Must(roles.Create(su, role.Role{ID: "sales", Name: "Vertrieb"}))
	gid := std.Must(groups.Create(su, group.Group{Name: "Team Nord"}))
	anna := std.Must(users.Create(su, user.ShortRegistrationUser{Firstname: "Anna", Lastname: "Muster", Email: "anna@example.com"}))

	if err := users.AddGroupMembers(su, gid, []user.ID{anna.ID}); err != nil {
		t.Fatal(err)
	}

	if err := users.UpdateGroupRoles(su, gid, []role.ID{rid}); err != nil {
		t.Fatal(err)
	}

	w := app.Open(t, admin, "admin/accounts", nagotest.Size(400, 900))
	w.Click(w.Find(nagotest.Label("Mit Anna Muster (anna@example.com) interagieren")))
	w.Click(w.Find(nagotest.Label("Rollen")))

	w.Find(nagotest.Text("Vertrieb (über Team Nord)")).Exactly(1)
	// the inherited role is not assigned directly, otherwise saving the dialog would turn it into a direct one
	w.Find(nagotest.Text("Es sind keine Rollen ausgewählt, durch die Berechtigungen vererbt werden.")).Exactly(1)
}

// A provisioned account shows why its name, mail address and status cannot be changed, and its memberships in
// provisioned groups are read-only and not offered by the picker.
func TestUserDialogShowsProvisionedAccountReadOnly(t *testing.T) {
	app, cfg, admin := newAdminApp(t)
	users := std.Must(cfg.UserManagement()).UseCases
	groups := std.Must(cfg.GroupManagement()).UseCases
	rdb := std.Must(cfg.RDB())
	su := user.SU()

	// an inactive account gets no verification mail, which would be delivered by the network
	uid, err := users.Provision(su, "", user.ProvisionedUser{Email: "paul@example.com", Firstname: "Paul", Lastname: "Provisioniert", DeleteAfter: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}

	entra := std.Must(groups.Create(su, group.Group{Name: "Entra-Gruppe", Provisioned: true}))
	std.Must(groups.Create(su, group.Group{Name: "Lokale Gruppe"}))

	// the directory adds the member itself
	if err := rdb.Put(rebac.Triple{
		Source:   rebac.Entity{Namespace: group.Namespace, Instance: rebac.Instance(entra)},
		Relation: rebac.Member,
		Target:   rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(uid)},
	}); err != nil {
		t.Fatal(err)
	}

	w := app.Open(t, admin, "admin/accounts", nagotest.Size(400, 900))
	w.Click(w.Find(nagotest.Label("Mit Paul Provisioniert (paul@example.com) interagieren")))
	w.Find(nagotest.Text("Dieses Konto wird über den Verzeichnisdienst verwaltet. Name, E-Mail-Adresse und Status lassen sich nur dort ändern.")).Exactly(1)

	for _, label := range []string{"Vorname", "Nachname", "E-Mail Adresse"} {
		field := w.Find(nagotest.And(nagotest.Type[*proto.TextField](), nagotest.Label(label))).Node().Component.(*proto.TextField)
		if !field.Disabled {
			t.Fatalf("%s must be read-only", label)
		}
	}

	w.Click(w.Find(nagotest.Label("Gruppen")))
	w.Find(nagotest.Text("Mitgliedschaften über den Verzeichnisdienst")).Exactly(1)
	w.Find(nagotest.Text("Entra-Gruppe")).Exactly(1)

	// the picker offers the local group only, its trigger is the text field within the accessible button
	w.Click(w.Find(nagotest.Label("Gruppen, nichts gewählt")).Find(nagotest.Type[*proto.TextField]()))
	w.Find(nagotest.Text("Lokale Gruppe")).Exactly(1)
	w.Find(nagotest.Text("Entra-Gruppe")).Exactly(1)
	w.Click(w.Find(nagotest.Label("0 übernehmen")))
	w.Find(nagotest.Text("Entra-Gruppe")).Exactly(1)

	w.Click(w.Find(nagotest.Label("Sonstiges")))
	w.FindAll(nagotest.Label("Nutzer deaktivieren")).None()
	w.FindAll(nagotest.Label("Nutzer aktivieren")).None()
	w.FindAll(nagotest.Label("E-Mail-Adresse ändern")).None()
}

// The list shows the deletion mark of an account and the dialog removes it.
func TestUserDialogRemovesDeletionMark(t *testing.T) {
	app, cfg, admin := newAdminApp(t)
	users := std.Must(cfg.UserManagement()).UseCases
	su := user.SU()

	anna := std.Must(users.Create(su, user.ShortRegistrationUser{Firstname: "Anna", Lastname: "Muster", Email: "anna@example.com"}))
	if err := users.ScheduleDeletion(su, anna.ID, time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	w := app.Open(t, admin, "admin/accounts", nagotest.Size(400, 900))
	w.Find(nagotest.Text("Wird am 02.01.2027 gelöscht")).Exactly(1)

	w.Click(w.Find(nagotest.Label("Mit Anna Muster (anna@example.com) interagieren")))
	w.Find(nagotest.Label("Datum ändern")).Exactly(1)
	w.Click(w.Find(nagotest.Label("Löschung aufheben")))

	if at := std.Must(users.FindByID(su, anna.ID)).Unwrap().DeleteAt; !at.IsZero() {
		t.Fatalf("the deletion mark must be removed, got %v", at)
	}

	w.FindAll(nagotest.Label("Löschung aufheben")).None()
}

// newAdminApp starts the standard systems and returns an administrator with all permissions, logged in like in a
// browser.
func newAdminApp(t *testing.T) (*nagotest.App, *application.Configurator, auth.Subject) {
	t.Helper()

	var cfg *application.Configurator
	app := nagotest.New(t, func(c *application.Configurator) {
		cfg = c
		c.SetApplicationID("de.worldiety.usermembershiptest")
		if err := c.StandardSystems(); err != nil {
			t.Fatal(err)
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
