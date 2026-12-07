// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uirole_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/role"
	uirole "go.wdy.de/nago/application/role/ui"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/application/xerror"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/proto"
	"golang.org/x/text/language"
)

// TestRolesPageRefusesToDeleteProtectedRoles: in the list of roles, a managed role and a system role are never deleted,
// neither silently nor at all. Either the list offers no way to select them for deletion, or it refuses the deletion
// with a message the user can read: a message which names the role, or for a managed role shows the hint that the
// application manages it, and not the generic fallback of xerror ("Ein unerwarteter Fehler ist aufgetreten …" with a
// support code), which banners show when xerror.Present does not recognize the error. The role keeps its members and
// groups either way. The ordinary role, with the same members and groups, is deleted the same way through the list,
// which shows that the deletion would have worked without the protection.
//
// The scaffold renders the banner messages, like in an application. A message counts, if it is a text which appears
// after the confirmation and was not shown before it.
func TestRolesPageRefusesToDeleteProtectedRoles(t *testing.T) {
	bundle := i18n.Default.MustMatchBundle(language.German)
	hint := uirole.StrManagedRoleHint.Get(bundle)
	generic, _, _ := strings.Cut(xerror.StrUnexpectedMsgX.Get(bundle, i18n.String("token", "")), ".")
	if generic == "" {
		t.Fatal("premise: the generic message of xerror is empty")
	}

	cases := []struct {
		name      string
		rid       role.ID
		roleName  string
		protected bool
	}{
		{"managed role", "g", "Globale Rolle", true},
		{"system role", "nago.test.system", "Systemtest", true},
		{"counterpart: ordinary role", "r", "Von Hand", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			app, cfg, admin := newAdminAppWith(t, func(c *application.Configurator) error {
				c.SetDecorator(c.NewScaffold().Decorator())
				return nil
			})

			roles := std.Must(cfg.RoleManagement()).UseCases
			users := std.Must(cfg.UserManagement()).UseCases
			groups := std.Must(cfg.GroupManagement()).UseCases

			if _, err := roles.DeclareManaged(user.SU(), managedKey, role.Role{ID: "g", Name: "Globale Rolle", Description: "von der Anwendung"}); err != nil {
				t.Fatal(err)
			}

			if _, err := roles.Create(user.SU(), role.Role{ID: "r", Name: "Von Hand", Description: "in nago angelegt"}); err != nil {
				t.Fatal(err)
			}

			if err := cfg.DeclareSystemRole(role.Role{ID: "nago.test.system", Name: "Systemtest"}, role.PermFindAll); err != nil {
				t.Fatal(err)
			}

			anna := std.Must(users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "Anna", Lastname: "Muster", Email: "anna@example.com"}))
			sales := std.Must(groups.Create(user.SU(), group.Group{Name: "Vertrieb"}))
			if err := users.AddRoleMembers(user.SU(), c.rid, []user.ID{anna.ID}); err != nil {
				t.Fatal(err)
			}

			if err := users.UpdateRoleGroups(user.SU(), c.rid, []group.ID{sales}); err != nil {
				t.Fatal(err)
			}

			exists := func() bool { return std.Must(roles.FindByID(user.SU(), c.rid)).IsSome() }
			if !exists() {
				t.Fatalf("premise: role %s must exist", c.rid)
			}

			w := app.Open(t, admin, "admin/iam/roles")

			// select the row, if the list offers it
			offered, deleted := false, false
			if cb := rowCheckbox(t, w, c.rid); cb != nil && !bool(cb.Disabled) && !bool(cb.Invisible) {
				offered = true
				w.Type(w.Find(nagotest.Where("checkbox of "+string(c.rid), func(n nagotest.Node) bool {
					x, ok := n.Component.(*proto.Checkbox)
					return ok && x.InputValue == cb.InputValue
				})), "true")
			}

			// delete the selection, if the list offers it
			var before []string
			if offered && clickableOnce(w, nagotest.Text("Elemente löschen")) {
				w.Click(w.Find(nagotest.Text("Elemente löschen")))
				before = visibleTexts(w)
				if clickableOnce(w, nagotest.Label("Bestätigen")) {
					w.Click(w.Find(nagotest.Label("Bestätigen")))
				}

				deleted = true
			}

			if !c.protected {
				if !offered || !deleted {
					t.Fatalf("premise: the list must offer to delete the ordinary role (selectable %v, deletion offered %v)", offered, deleted)
				}

				if exists() {
					t.Fatal("the ordinary role was not deleted")
				}

				return
			}

			if !exists() {
				t.Fatalf("the protected role %s was deleted", c.rid)
			}

			if got := roleMembers(t, users, c.rid); !slices.Equal(got, []user.ID{anna.ID}) {
				t.Errorf("members of %s changed: %v, expected [anna]", c.rid, got)
			}

			if got := roleGroups(t, users, c.rid); !slices.Equal(got, []group.ID{sales}) {
				t.Errorf("groups of %s changed: %v, expected [Vertrieb]", c.rid, got)
			}

			if !deleted {
				t.Logf("the list offers no deletion of %s (selectable %v)", c.rid, offered)
				return
			}

			after := visibleTexts(w)
			if slices.ContainsFunc(after, func(s string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(generic)) }) {
				t.Errorf("the refusal shows the generic message %q instead of the reason: %q", generic, after)
			}

			var shown []string
			for _, s := range after {
				if !slices.Contains(before, s) {
					shown = append(shown, s)
				}
			}

			names := func(s string) bool {
				return strings.Contains(s, c.roleName) || (c.rid == "g" && strings.Contains(s, hint))
			}

			t.Logf("new texts after the confirmation: %q", shown)
			if !slices.ContainsFunc(shown, names) {
				t.Errorf("no message names the role %q or shows the hint of a managed role; new texts after the confirmation: %q", c.roleName, shown)
			}
		})
	}
}

// rowCheckbox returns the checkbox in the row of the table of roles, which shows the identifier rid, or nil, if that
// row has none. The test fails, if no row shows rid.
func rowCheckbox(t *testing.T, w *nagotest.Window, rid role.ID) *proto.Checkbox {
	t.Helper()

	table := w.Find(nagotest.Type[*proto.Table]()).Node().Component.(*proto.Table)
	for _, row := range table.Rows {
		var cb *proto.Checkbox
		found := false
		for _, cell := range row.Cells {
			for _, c := range allComponents(cell.Content) {
				switch x := c.(type) {
				case *proto.TextView:
					if string(x.Value) == string(rid) {
						found = true
					}
				case *proto.Checkbox:
					if cb == nil {
						cb = x
					}
				}
			}
		}

		if found {
			return cb
		}
	}

	t.Fatalf("premise: no row of the list shows the identifier %q", rid)
	return nil
}

// allComponents returns c and all components below it.
func allComponents(c proto.Component) []proto.Component {
	var res []proto.Component
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return
			}

			if comp, ok := v.Interface().(proto.Component); ok && v.Kind() == reflect.Pointer {
				res = append(res, comp)
			}

			walk(v.Elem())
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Field(i).CanInterface() {
					walk(v.Field(i))
				}
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		default:
		}
	}

	walk(reflect.ValueOf(c))
	return res
}

// clickableOnce reports, whether exactly one visible and enabled node matches m.
func clickableOnce(w *nagotest.Window, m nagotest.Matcher) bool {
	nodes := w.FindAll(m).Nodes()
	if len(nodes) != 1 {
		return false
	}

	for _, c := range append(slices.Clone(nodes[0].Parents), nodes[0].Component) {
		v := reflect.Indirect(reflect.ValueOf(c))
		for _, f := range []string{"Disabled", "Invisible"} {
			if fv := v.FieldByName(f); fv.IsValid() && fv.Kind() == reflect.Bool && fv.Bool() {
				return false
			}
		}
	}

	return true
}

// visibleTexts returns the values of all visible text views of the window.
func visibleTexts(w *nagotest.Window) []string {
	var res []string
	for _, n := range w.FindAll(nagotest.Type[*proto.TextView]()).Nodes() {
		invisible := false
		for _, c := range append(slices.Clone(n.Parents), n.Component) {
			if fv := reflect.Indirect(reflect.ValueOf(c)).FieldByName("Invisible"); fv.IsValid() && fv.Kind() == reflect.Bool && fv.Bool() {
				invisible = true
			}
		}

		if v := string(n.Component.(*proto.TextView).Value); v != "" && !invisible {
			res = append(res, v)
		}
	}

	return res
}

func roleMembers(t *testing.T, users user.UseCases, rid role.ID) []user.ID {
	t.Helper()

	var res []user.ID
	for uid, err := range users.ListRoleMembers(user.SU(), rid) {
		if err != nil {
			t.Fatal(err)
		}

		res = append(res, uid)
	}

	return res
}

func roleGroups(t *testing.T, users user.UseCases, rid role.ID) []group.ID {
	t.Helper()

	var res []group.ID
	for gid, err := range users.ListRoleGroups(user.SU(), rid) {
		if err != nil {
			t.Fatal(err)
		}

		res = append(res, gid)
	}

	return res
}
