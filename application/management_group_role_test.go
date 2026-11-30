// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application_test

import (
	"slices"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
)

// TestRolesOfGroups covers, that the members of a group inherit the roles of the group, including the permissions
// and the role checks, and that removing the membership takes them away again.
func TestRolesOfGroups(t *testing.T) {
	c := newApp(t)
	users := std.Must(c.UserManagement()).UseCases
	groups := std.Must(c.GroupManagement()).UseCases
	roles := std.Must(c.RoleManagement()).UseCases
	su := user.SU()

	rid := std.Must(roles.Create(su, role.Role{ID: "sales.role", Name: "Vertrieb"}))
	perm := role.PermFindAll
	if err := roles.UpdatePermissions(su, rid, []permission.ID{perm}); err != nil {
		t.Fatal(err)
	}

	gid := std.Must(groups.Create(su, group.Group{Name: "Vertrieb"}))
	uid := std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{Email: "anna@example.com", Firstname: "Anna"}, nil))
	subject := std.Must(users.SubjectFromUser(su, uid)).Unwrap()

	if subject.HasPermission(perm) || subject.HasRole(rid) {
		t.Fatal("the user must not have the role yet")
	}

	if err := users.AddGroupMembers(su, gid, []user.ID{uid}); err != nil {
		t.Fatal(err)
	}

	if err := users.UpdateGroupRoles(su, gid, []role.ID{rid}); err != nil {
		t.Fatal(err)
	}

	if !subject.HasPermission(perm) || !subject.HasRole(rid) || !slices.Contains(slices.Collect(subject.Roles()), rid) {
		t.Fatal("the user must inherit the role of the group")
	}

	if got := collect(t, users.ListRoles(su, uid)); len(got) != 0 {
		t.Fatalf("the role must not be assigned directly: %v", got)
	}

	if got := collect(t, users.ListInheritedRoles(su, uid)); !slices.Equal(got, []role.Membership{{Role: rid, Via: gid}}) {
		t.Fatalf("unexpected inherited roles: %v", got)
	}

	if got := collect(t, users.ListInheritedRoleMembers(su, rid)); !slices.Equal(got, []user.InheritedMember{{User: uid, Via: gid}}) {
		t.Fatalf("unexpected inherited members: %v", got)
	}

	if got := collect(t, users.ListRoleGroups(su, rid)); !slices.Equal(got, []group.ID{gid}) {
		t.Fatalf("unexpected groups of the role: %v", got)
	}

	if got := collect(t, users.ListGroupMembers(su, gid)); !slices.Equal(got, []user.ID{uid}) {
		t.Fatalf("unexpected members of the group: %v", got)
	}

	// a direct assignment and the inheritance coexist, removing the direct one keeps the inherited role
	if err := users.AddRoleMembers(su, rid, []user.ID{uid}); err != nil {
		t.Fatal(err)
	}

	if err := users.RemoveRoleMembers(su, rid, []user.ID{uid}); err != nil {
		t.Fatal(err)
	}

	if !subject.HasRole(rid) {
		t.Fatal("the inherited role must survive the removal of the direct assignment")
	}

	if err := users.RemoveGroupMembers(su, gid, []user.ID{uid}); err != nil {
		t.Fatal(err)
	}

	if subject.HasPermission(perm) || subject.HasRole(rid) {
		t.Fatal("the user must lose the role together with the membership")
	}
}

// TestProvisionedGroupMembers covers, that the members of a provisioned group cannot be changed within nago, and that
// replacing the groups of a user keeps its provisioned memberships.
func TestProvisionedGroupMembers(t *testing.T) {
	c := newApp(t)
	users := std.Must(c.UserManagement()).UseCases
	groups := std.Must(c.GroupManagement()).UseCases
	rdb := std.Must(c.RDB())
	su := user.SU()

	provisioned := std.Must(groups.Create(su, group.Group{Name: "Entra", Provisioned: true}))
	local := std.Must(groups.Create(su, group.Group{Name: "Lokal"}))
	uid := std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{Email: "ben@example.com", Firstname: "Ben"}, nil))

	if err := users.AddGroupMembers(su, provisioned, []user.ID{uid}); err == nil {
		t.Fatal("the members of a provisioned group must not be changed")
	}

	// the directory adds the member itself
	if err := rdb.Put(rebac.Triple{
		Source:   rebac.Entity{Namespace: group.Namespace, Instance: rebac.Instance(provisioned)},
		Relation: rebac.Member,
		Target:   rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(uid)},
	}); err != nil {
		t.Fatal(err)
	}

	if err := users.UpdateOtherGroups(su, uid, []group.ID{local}); err != nil {
		t.Fatal(err)
	}

	got := collect(t, users.ListGroups(su, uid))
	slices.Sort(got)
	want := []group.ID{provisioned, local}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}

	// an update of the name keeps the flag
	if err := groups.Update(su, group.Group{ID: provisioned, Name: "Entra umbenannt"}); err != nil {
		t.Fatal(err)
	}

	if !std.Must(groups.FindByID(su, provisioned)).Unwrap().Provisioned {
		t.Fatal("the update must keep the provisioned flag")
	}
}

// TestDeletedUserLeavesNoRelations covers, that deleting a user removes its memberships.
func TestDeletedUserLeavesNoRelations(t *testing.T) {
	c := newApp(t)
	users := std.Must(c.UserManagement()).UseCases
	groups := std.Must(c.GroupManagement()).UseCases
	rdb := std.Must(c.RDB())
	su := user.SU()

	gid := std.Must(groups.Create(su, group.Group{Name: "Team"}))
	uid := std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{Email: "carla@example.com", Firstname: "Carla"}, nil))
	if err := users.AddGroupMembers(su, gid, []user.ID{uid}); err != nil {
		t.Fatal(err)
	}

	if err := users.Delete(su, uid); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		n := 0
		for _, err := range rdb.Query(rebac.Select().Where().Target().Is(user.Namespace, rebac.Instance(uid))) {
			if err != nil {
				t.Fatal(err)
			}
			n++
		}

		if n == 0 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("the user still has %d relations", n)
		}

		time.Sleep(10 * time.Millisecond)
	}

	if err := groups.Delete(su, gid); err != nil {
		t.Fatal(err)
	}
}

func collect[T any](t *testing.T, it func(yield func(T, error) bool)) []T {
	t.Helper()

	var res []T
	for v, err := range it {
		if err != nil {
			t.Fatal(err)
		}

		res = append(res, v)
	}

	return res
}

func newApp(t *testing.T) *application.Configurator {
	t.Helper()

	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.grouproletest")
	})

	return app.Configurator()
}

// TestGroupWithRolesNeedsRolePermission covers, that adding a member to a group, which passes on roles, requires the
// permission to assign roles, because the new member gets them.
func TestGroupWithRolesNeedsRolePermission(t *testing.T) {
	c := newApp(t)
	users := std.Must(c.UserManagement()).UseCases
	groups := std.Must(c.GroupManagement()).UseCases
	roles := std.Must(c.RoleManagement()).UseCases
	su := user.SU()

	// a group manager may manage group memberships, but not roles
	managerRole := std.Must(roles.Create(su, role.Role{ID: "group.manager", Name: "Gruppenverwaltung"}))
	if err := roles.UpdatePermissions(su, managerRole, []permission.ID{user.PermUpdateOtherGroups, user.PermFindAll}); err != nil {
		t.Fatal(err)
	}

	managerID := std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{Email: "manager@example.com", Firstname: "Mia"}, nil))
	if err := users.AddRoleMembers(su, managerRole, []user.ID{managerID}); err != nil {
		t.Fatal(err)
	}

	manager := std.Must(users.SubjectFromUser(su, managerID)).Unwrap()

	admins := std.Must(roles.Create(su, role.Role{ID: "admins", Name: "Admins"}))
	plain := std.Must(groups.Create(su, group.Group{Name: "Ohne Rollen"}))
	privileged := std.Must(groups.Create(su, group.Group{Name: "Admins"}))
	if err := users.UpdateGroupRoles(su, privileged, []role.ID{admins}); err != nil {
		t.Fatal(err)
	}

	if err := users.AddGroupMembers(manager, plain, []user.ID{managerID}); err != nil {
		t.Fatalf("a group without roles must be manageable: %v", err)
	}

	if err := users.AddGroupMembers(manager, privileged, []user.ID{managerID}); err == nil {
		t.Fatal("a group with roles must require the permission to assign roles")
	}

	if err := users.UpdateOtherGroups(manager, managerID, []group.ID{plain, privileged}); err == nil {
		t.Fatal("joining a group with roles must require the permission to assign roles")
	}

	if err := users.AddUserToGroup(manager, managerID, privileged); err == nil {
		t.Fatal("joining a group with roles must require the permission to assign roles")
	}

	if manager.HasRole(admins) {
		t.Fatal("the manager must not have become an admin")
	}
}

// TestRolesUnderConcurrentWrites covers, that resolving the roles of groups does not deadlock with concurrent
// writes, which happens, if a query is entered recursively while it scans.
func TestRolesUnderConcurrentWrites(t *testing.T) {
	c := newApp(t)
	users := std.Must(c.UserManagement()).UseCases
	groups := std.Must(c.GroupManagement()).UseCases
	roles := std.Must(c.RoleManagement()).UseCases
	rdb := std.Must(c.RDB())
	su := user.SU()

	rid := std.Must(roles.Create(su, role.Role{ID: "readers", Name: "Leser"}))
	gid := std.Must(groups.Create(su, group.Group{Name: "Team"}))
	uid := std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{Email: "nora@example.com", Firstname: "Nora"}, nil))
	if err := users.AddGroupMembers(su, gid, []user.ID{uid}); err != nil {
		t.Fatal(err)
	}

	if err := users.UpdateGroupRoles(su, gid, []role.ID{rid}); err != nil {
		t.Fatal(err)
	}

	subject := std.Must(users.SubjectFromUser(su, uid)).Unwrap()
	stop := make(chan struct{})
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		triple := rebac.Triple{
			Source:   rebac.Entity{Namespace: group.Namespace, Instance: "other"},
			Relation: rebac.Member,
			Target:   rebac.Entity{Namespace: user.Namespace, Instance: "nobody"},
		}

		for {
			select {
			case <-stop:
				return
			default:
			}

			_ = rdb.Put(triple)
			_ = rdb.Delete(triple)
		}
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 2000 {
			if !subject.HasRole(rid) {
				t.Error("the inherited role is missing")
				return
			}

			_ = slices.Collect(subject.Roles())
		}
	}()

	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("resolving the roles deadlocks with concurrent writes")
	}

	close(stop)
	<-writerDone
}
