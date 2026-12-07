// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uirole_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	uirole "go.wdy.de/nago/application/role/ui"
	"go.wdy.de/nago/application/token"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"golang.org/x/text/language"
)

const managedKey = "test.global_role"

// managedApp is an application with the standard systems and tokens, an administrator with all permissions like the
// instance owner, a token with all permissions, a managed role "g" and an ordinary role "r".
type managedApp struct {
	app   *nagotest.App
	cfg   *application.Configurator
	admin auth.Subject
	token auth.Subject
	roles role.UseCases
	users user.UseCases
}

func newManagedApp(t *testing.T) managedApp {
	t.Helper()

	app, cfg, admin := newAdminAppWith(t, func(c *application.Configurator) error {
		_, err := c.TokenManagement()
		return err
	})

	m := managedApp{
		app:   app,
		cfg:   cfg,
		admin: admin,
		roles: std.Must(cfg.RoleManagement()).UseCases,
		users: std.Must(cfg.UserManagement()).UseCases,
	}

	var all []permission.ID
	for perm := range permission.All() {
		all = append(all, perm.ID)
	}

	tokens := std.Must(cfg.TokenManagement()).UseCases
	_, plaintext, err := tokens.Create(user.SU(), token.CreationData{Name: "alles", Permissions: all})
	if err != nil {
		t.Fatal(err)
	}

	m.token = std.Must(tokens.AuthenticateSubject(plaintext))
	if !m.token.Valid() || !m.token.HasPermission(role.PermDelete) || !m.admin.HasPermission(role.PermDelete) {
		t.Fatal("premise: the token and the administrator must hold every permission")
	}

	if _, err := m.roles.DeclareManaged(user.SU(), managedKey, role.Role{ID: "g", Name: "Globale Rolle", Description: "von der Anwendung"}); err != nil {
		t.Fatal(err)
	}

	if _, err := m.roles.Create(user.SU(), role.Role{ID: "r", Name: "Von Hand", Description: "in nago angelegt"}); err != nil {
		t.Fatal(err)
	}

	return m
}

func (m managedApp) find(t *testing.T, id role.ID) (role.Role, bool) {
	t.Helper()
	opt := std.Must(m.roles.FindByID(user.SU(), id))
	return opt.UnwrapOr(role.Role{}), opt.IsSome()
}

func (m managedApp) permissions(t *testing.T, id role.ID) []permission.ID {
	t.Helper()
	var res []permission.ID
	for pid, err := range m.roles.ListPermissions(user.SU(), id) {
		if err != nil {
			t.Fatal(err)
		}
		res = append(res, pid)
	}

	return res
}

// TestManagedRoleRefusesOwnerAndToken: neither the instance owner with all permissions nor a token with all
// permissions changes a managed role, through the regular use cases nor through the ones for managed roles, while
// the regular use cases change an ordinary role for both and the system user reaches the managed one.
func TestManagedRoleRefusesOwnerAndToken(t *testing.T) {
	type action struct {
		name string
		do   func(m managedApp, s auth.Subject, id role.ID) error
		took func(t *testing.T, m managedApp, id role.ID) bool
	}

	renamed := func(t *testing.T, m managedApp, id role.ID) bool {
		r, _ := m.find(t, id)
		return r.Name == "Umbenannt"
	}

	regular := []action{
		{
			name: "rename",
			do: func(m managedApp, s auth.Subject, id role.ID) error {
				r, _ := m.find(t, id)
				r.Name = "Umbenannt"
				return m.roles.Update(s, r)
			},
			took: renamed,
		},
		{
			name: "delete",
			do:   func(m managedApp, s auth.Subject, id role.ID) error { return m.roles.Delete(s, id) },
			took: func(t *testing.T, m managedApp, id role.ID) bool { _, ok := m.find(t, id); return !ok },
		},
		{
			name: "replace permissions",
			do: func(m managedApp, s auth.Subject, id role.ID) error {
				return m.roles.UpdatePermissions(s, id, []permission.ID{user.PermFindAll})
			},
			took: func(t *testing.T, m managedApp, id role.ID) bool {
				return slices.Equal(m.permissions(t, id), []permission.ID{user.PermFindAll})
			},
		},
		{
			name: "add a permission",
			do: func(m managedApp, s auth.Subject, id role.ID) error {
				return m.roles.UpsertPermissions(s, id, []permission.ID{user.PermFindAll})
			},
			took: func(t *testing.T, m managedApp, id role.ID) bool {
				return slices.Contains(m.permissions(t, id), user.PermFindAll)
			},
		},
	}

	subjects := []struct {
		name string
		get  func(m managedApp) auth.Subject
	}{
		{"instance owner", func(m managedApp) auth.Subject { return m.admin }},
		{"token", func(m managedApp) auth.Subject { return m.token }},
	}

	for _, a := range regular {
		for _, s := range subjects {
			t.Run(a.name+"/"+s.name+"/managed", func(t *testing.T) {
				m := newManagedApp(t)
				before, _ := m.find(t, "g")

				if err := a.do(m, s.get(m), "g"); !errors.Is(err, role.ErrManagedRole) {
					t.Fatalf("expected ErrManagedRole, got %v", err)
				}

				if after, ok := m.find(t, "g"); !ok || after != before || len(m.permissions(t, "g")) != 0 {
					t.Fatalf("the managed role changed: %+v -> %+v (exists %v), permissions %v", before, after, ok, m.permissions(t, "g"))
				}
			})

			t.Run(a.name+"/"+s.name+"/ordinary", func(t *testing.T) {
				m := newManagedApp(t)
				if err := a.do(m, s.get(m), "r"); err != nil {
					t.Fatalf("expected success, got %v", err)
				}

				if !a.took(t, m, "r") {
					t.Fatal("the call succeeded without effect")
				}
			})
		}
	}

	managed := []struct {
		name string
		do   func(m managedApp, s auth.Subject) error
		took func(t *testing.T, m managedApp) bool
	}{
		{
			name: "declare with another name",
			do: func(m managedApp, s auth.Subject) error {
				_, err := m.roles.DeclareManaged(s, managedKey, role.Role{ID: "g", Name: "Umbenannt"})
				return err
			},
			took: func(t *testing.T, m managedApp) bool { return renamed(t, m, "g") },
		},
		{
			name: "adopt the ordinary role",
			do: func(m managedApp, s auth.Subject) error {
				_, err := m.roles.DeclareManaged(s, managedKey, role.Role{ID: "r", Name: "Übernommen"})
				return err
			},
			took: func(t *testing.T, m managedApp) bool { r, _ := m.find(t, "r"); return r.Managed == managedKey },
		},
		{
			name: "delete managed",
			do:   func(m managedApp, s auth.Subject) error { return m.roles.DeleteManaged(s, managedKey, "g") },
			took: func(t *testing.T, m managedApp) bool { _, ok := m.find(t, "g"); return !ok },
		},
	}

	for _, a := range managed {
		for _, s := range subjects {
			t.Run(a.name+"/"+s.name+"/refused", func(t *testing.T) {
				m := newManagedApp(t)
				g, _ := m.find(t, "g")
				r, _ := m.find(t, "r")

				if err := a.do(m, s.get(m)); err == nil {
					t.Fatal("expected a refusal")
				}

				if g2, _ := m.find(t, "g"); g2 != g {
					t.Fatalf("g changed: %+v -> %+v", g, g2)
				}

				if r2, _ := m.find(t, "r"); r2 != r {
					t.Fatalf("r changed: %+v -> %+v", r, r2)
				}
			})
		}

		t.Run(a.name+"/system user/succeeds", func(t *testing.T) {
			m := newManagedApp(t)
			if err := a.do(m, m.cfg.SysUser()); err != nil {
				t.Fatalf("expected success, got %v", err)
			}

			if !a.took(t, m) {
				t.Fatal("the call succeeded without effect")
			}
		})
	}
}

// TestManagedRoleMembersAssignable: the instance owner gives and takes people and groups at a managed role through
// the user management, exactly like at an ordinary role.
func TestManagedRoleMembersAssignable(t *testing.T) {
	ways := []struct {
		name string
		give func(m managedApp, rid role.ID, uid user.ID, gid group.ID) error
		take func(m managedApp, rid role.ID, uid user.ID, gid group.ID) error
	}{
		{
			name: "AddRoleMembers / RemoveRoleMembers",
			give: func(m managedApp, rid role.ID, uid user.ID, gid group.ID) error {
				return m.users.AddRoleMembers(m.admin, rid, []user.ID{uid})
			},
			take: func(m managedApp, rid role.ID, uid user.ID, gid group.ID) error {
				return m.users.RemoveRoleMembers(m.admin, rid, []user.ID{uid})
			},
		},
		{
			name: "UpdateRoleGroups",
			give: func(m managedApp, rid role.ID, uid user.ID, gid group.ID) error {
				return m.users.UpdateRoleGroups(m.admin, rid, []group.ID{gid})
			},
			take: func(m managedApp, rid role.ID, uid user.ID, gid group.ID) error {
				return m.users.UpdateRoleGroups(m.admin, rid, nil)
			},
		},
		{
			name: "UpdateOtherRoles",
			give: func(m managedApp, rid role.ID, uid user.ID, gid group.ID) error {
				return m.users.UpdateOtherRoles(m.admin, uid, []role.ID{rid})
			},
			take: func(m managedApp, rid role.ID, uid user.ID, gid group.ID) error {
				return m.users.UpdateOtherRoles(m.admin, uid, nil)
			},
		},
	}

	for _, w := range ways {
		for _, rid := range []role.ID{"g", "r"} {
			t.Run(w.name+"/"+string(rid), func(t *testing.T) {
				m := newManagedApp(t)
				groups := std.Must(m.cfg.GroupManagement()).UseCases
				rdb := std.Must(m.cfg.RDB())

				lea := std.Must(m.users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "Lea", Lastname: "Muster", Email: "lea@example.com"}))
				gid := std.Must(groups.Create(user.SU(), group.Group{Name: "Vertrieb"}))
				if err := m.users.AddGroupMembers(user.SU(), gid, []user.ID{lea.ID}); err != nil {
					t.Fatal(err)
				}

				subject := std.Must(m.users.SubjectFromUser(user.SU(), lea.ID)).Unwrap()
				has := func() bool {
					return std.Must(role.HasMember(rdb, rid, rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(subject.ID())}))
				}

				if has() {
					t.Fatal("premise: lea must not have the role yet")
				}

				if err := w.give(m, rid, lea.ID, gid); err != nil {
					t.Fatalf("cannot give: %v", err)
				}

				if !has() {
					t.Fatal("lea does not have the role")
				}

				if err := w.take(m, rid, lea.ID, gid); err != nil {
					t.Fatalf("cannot take: %v", err)
				}

				if has() {
					t.Fatal("lea still has the role")
				}
			})
		}
	}
}

// TestRolePageOfManagedRole: the page of a managed role explains that the application manages it and offers no
// saving and no permissions, but its members are assigned there. The page of an ordinary role is the counterpart.
func TestRolePageOfManagedRole(t *testing.T) {
	hint := uirole.StrManagedRoleHint.Get(i18n.Default.MustMatchBundle(language.German))
	save := "Speichern"
	permissions := "Berechtigung"

	cases := []struct {
		rid     role.ID
		managed bool
	}{
		{"g", true},
		{"r", false},
	}

	for _, c := range cases {
		t.Run(string(c.rid), func(t *testing.T) {
			m := newManagedApp(t)
			anna := std.Must(m.users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "Anna", Lastname: "Muster", Email: "anna@example.com"}))

			w := m.app.Open(t, m.admin, "admin/iam/roles/role", nagotest.Values(core.Values{"role": string(c.rid)}))

			if c.managed {
				w.FindAll(nagotest.Text(hint)).Exactly(1)
				w.FindAll(nagotest.Label(save)).None()
				w.FindAll(nagotest.Label(permissions)).None()
			} else {
				w.FindAll(nagotest.Text(hint)).None()
				w.FindAll(nagotest.Label(save)).Exactly(1)
				w.FindAll(nagotest.Label(permissions)).Exactly(1)
			}

			w.Click(w.Find(nagotest.Label("Mitglieder hinzufügen")))
			w.Type(checkboxOf(w, "Anna Muster"), "true")
			w.Click(w.Find(nagotest.Label("1 übernehmen")))

			var got []user.ID
			for uid, err := range m.users.ListRoleMembers(user.SU(), c.rid) {
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, uid)
			}

			if !slices.Equal(got, []user.ID{anna.ID}) {
				t.Fatalf("expected anna as member, got %v", got)
			}
		})
	}
}

// TestRolesPageShowsIdentifier: two roles of the same name are told apart by their identifier in the list, and a
// managed role is marked as such.
func TestRolesPageShowsIdentifier(t *testing.T) {
	m := newManagedApp(t)
	if _, err := m.roles.Create(user.SU(), role.Role{ID: "zweite", Name: "Globale Rolle"}); err != nil {
		t.Fatal(err)
	}

	w := m.app.Open(t, m.admin, "admin/iam/roles")
	managed := role.StrLabelManaged.Get(i18n.Default.MustMatchBundle(language.German))

	rows := map[string][]string{} // identifier -> texts of the row
	table := w.Find(nagotest.Type[*proto.Table]()).Node().Component.(*proto.Table)
	for _, row := range table.Rows {
		var texts []string
		for _, cell := range row.Cells {
			if tv, ok := cell.Content.(*proto.TextView); ok {
				texts = append(texts, string(tv.Value))
			}
		}

		for _, id := range []string{"g", "r", "zweite"} {
			if slices.Contains(texts, id) {
				rows[id] = texts
			}
		}
	}

	cases := []struct {
		id      string
		name    string
		managed bool
	}{
		{"g", "Globale Rolle", true},
		{"zweite", "Globale Rolle", false},
		{"r", "Von Hand", false},
	}

	for _, c := range cases {
		texts, ok := rows[c.id]
		if !ok {
			t.Fatalf("no row shows the identifier %q", c.id)
		}

		if !slices.Contains(texts, c.name) {
			t.Errorf("row %q does not show the name %q: %v", c.id, c.name, texts)
		}

		if slices.Contains(texts, managed) != c.managed {
			t.Errorf("row %q: expected managed mark %v: %v", c.id, c.managed, texts)
		}
	}
}
