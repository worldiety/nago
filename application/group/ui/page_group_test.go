// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uigroup_test

import (
	"slices"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// An administrator adds a user to a group by the picker of the members and removes the user again by the button of
// its row.
func TestGroupPageAddsAndRemovesMembers(t *testing.T) {
	app, cfg, admin := newAdminApp(t)
	users := std.Must(cfg.UserManagement()).UseCases
	groups := std.Must(cfg.GroupManagement()).UseCases

	gid := std.Must(groups.Create(user.SU(), group.Group{Name: "Vertrieb"}))
	erika := std.Must(users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "Erika", Lastname: "Mustermann", Email: "erika@example.com"}))

	w := app.Open(t, admin, "admin/groups/group", nagotest.Values(core.Values{"group": string(gid)}))
	w.Find(nagotest.Text("Keine Mitglieder vorhanden.")).Exactly(1)

	w.Click(w.Find(nagotest.Label("Mitglieder hinzufügen")))
	w.Type(checkboxOf(w, "Erika Mustermann"), "true")
	w.Click(w.Find(nagotest.Label("1 übernehmen")))

	if got := members(t, users, gid); !slices.Equal(got, []user.ID{erika.ID}) {
		t.Fatalf("expected erika as member, got %v", got)
	}

	w.FindAll(nagotest.Type[*proto.Modal]()).None()
	w.Find(nagotest.Text("erika@example.com")).Exactly(1)
	w.Find(nagotest.Text("1 Mitglied")).Exactly(1)

	w.Click(w.Find(nagotest.Label("Erika Mustermann entfernen")))

	if got := members(t, users, gid); len(got) != 0 {
		t.Fatalf("expected no members, got %v", got)
	}

	w.Find(nagotest.Text("Keine Mitglieder vorhanden.")).Exactly(1)

	// several members are added at once and removed by the selection
	maxi := std.Must(users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "Max", Lastname: "Mustermann", Email: "max@example.com"}))
	w.Click(w.Find(nagotest.Label("Mitglieder hinzufügen")))
	w.Type(checkboxOf(w, "Erika Mustermann"), "true")
	w.Type(checkboxOf(w, "Max Mustermann"), "true")
	w.Click(w.Find(nagotest.Label("2 übernehmen")))

	got := members(t, users, gid)
	slices.Sort(got)
	want := []user.ID{erika.ID, maxi.ID}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}

	// the search narrows the list and the counter
	w.Type(w.Find(nagotest.ID("nago.group.members."+string(gid)+".search")), "max")
	w.Find(nagotest.Text("1 von 2 Mitgliedern angezeigt")).Exactly(1)
	w.FindAll(nagotest.Text("erika@example.com")).None()
	w.Type(w.Find(nagotest.ID("nago.group.members."+string(gid)+".search")), "")

	w.Type(w.Find(nagotest.ID("nago.group.members."+string(gid)+".select-all")), "true")
	w.Click(w.Find(nagotest.Label("2 ausgewählte entfernen")))
	w.Click(w.Find(nagotest.Label("Bestätigen")))

	if got := members(t, users, gid); len(got) != 0 {
		t.Fatalf("expected no members, got %v", got)
	}

	w.Find(nagotest.Text("Keine Mitglieder vorhanden.")).Exactly(1)
}

// The name and the members of a group, which the directory manages, are shown read-only. Its roles stay editable.
func TestGroupPageShowsProvisionedGroupReadOnly(t *testing.T) {
	app, cfg, admin := newAdminApp(t)
	users := std.Must(cfg.UserManagement()).UseCases
	groups := std.Must(cfg.GroupManagement()).UseCases
	rdb := std.Must(cfg.RDB())

	gid := std.Must(groups.Create(user.SU(), group.Group{Name: "Entra", Provisioned: true}))
	erika := std.Must(users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "Erika", Lastname: "Mustermann", Email: "erika@example.com"}))

	// the directory adds the member itself
	if err := rdb.Put(rebac.Triple{
		Source:   rebac.Entity{Namespace: group.Namespace, Instance: rebac.Instance(gid)},
		Relation: rebac.Member,
		Target:   rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(erika.ID)},
	}); err != nil {
		t.Fatal(err)
	}

	w := app.Open(t, admin, "admin/groups/group", nagotest.Values(core.Values{"group": string(gid)}))
	w.Find(nagotest.Text("Wird über den Verzeichnisdienst verwaltet.")).Exactly(1)
	w.Find(nagotest.Text("Die Mitglieder werden über den Verzeichnisdienst verwaltet und lassen sich hier nicht ändern.")).Exactly(1)
	w.Find(nagotest.Text("Erika Mustermann")).Exactly(1)
	w.Find(nagotest.Text("1 Mitglied")).Exactly(1)

	w.FindAll(nagotest.Label("Mitglieder hinzufügen")).None()
	w.FindAll(nagotest.Label("Erika Mustermann entfernen")).None()
	w.FindAll(nagotest.Text("alle angezeigten Mitglieder wählen")).None()

	name := w.Find(nagotest.And(nagotest.Type[*proto.TextField](), nagotest.Label("Name"))).Node().Component.(*proto.TextField)
	if !name.Disabled {
		t.Fatal("the name of a provisioned group must be read-only")
	}

	// the roles belong to nago
	roles := w.Find(nagotest.And(nagotest.Type[*proto.TextField](), nagotest.Label("Rollen"))).Node().Component.(*proto.TextField)
	if roles.Disabled {
		t.Fatal("the roles of a provisioned group must stay editable")
	}
}

// The list marks a group, which the directory manages, and refuses to delete it.
func TestGroupsPageRefusesToDeleteProvisionedGroups(t *testing.T) {
	app, cfg, admin := newAdminApp(t)
	groups := std.Must(cfg.GroupManagement()).UseCases

	entra := std.Must(groups.Create(user.SU(), group.Group{Name: "Entra", Provisioned: true}))
	local := std.Must(groups.Create(user.SU(), group.Group{Name: "Lokal"}))

	w := app.Open(t, admin, "admin/groups")
	w.Find(nagotest.Text("Verzeichnisdienst")).Exactly(1)

	for _, name := range []string{"Entra", "Lokal"} {
		w.Type(w.Find(nagotest.Label(name+" auswählen")).Find(nagotest.Type[*proto.Checkbox]()), "true")
	}

	w.Click(w.Find(nagotest.Text("Elemente löschen")))
	w.Click(w.Find(nagotest.Label("Bestätigen")))
	w.Find(nagotest.TextContains("lässt sich nur dort löschen")).Exactly(1)

	for _, gid := range []group.ID{entra, local} {
		if std.Must(groups.FindByID(user.SU(), gid)).IsNone() {
			t.Fatalf("group %s must not be deleted", gid)
		}
	}

	// a local group is deleted
	w.Click(w.Find(nagotest.Label("Abbrechen")))
	w.Type(w.Find(nagotest.Label("Entra abwählen")).Find(nagotest.Type[*proto.Checkbox]()), "false")
	w.Click(w.Find(nagotest.Text("Elemente löschen")))
	w.Click(w.Find(nagotest.Label("Bestätigen")))

	if std.Must(groups.FindByID(user.SU(), local)).IsSome() {
		t.Fatal("the local group must be deleted")
	}

	if std.Must(groups.FindByID(user.SU(), entra)).IsNone() {
		t.Fatal("the provisioned group must not be deleted")
	}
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

func members(t *testing.T, users user.UseCases, gid group.ID) []user.ID {
	t.Helper()

	var res []user.ID
	for uid, err := range users.ListGroupMembers(user.SU(), gid) {
		if err != nil {
			t.Fatal(err)
		}

		res = append(res, uid)
	}

	return res
}

// newAdminApp starts the standard systems and returns an administrator with all permissions, logged in like in a
// browser.
func newAdminApp(t *testing.T) (*nagotest.App, *application.Configurator, auth.Subject) {
	t.Helper()

	var cfg *application.Configurator
	app := nagotest.New(t, func(c *application.Configurator) {
		cfg = c
		c.SetApplicationID("de.worldiety.grouppagetest")
		if err := c.StandardSystems(); err != nil {
			t.Fatal(err)
		}

		// the scaffold shows the banner messages, like in an application
		c.SetDecorator(c.NewScaffold().Decorator())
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
