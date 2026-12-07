// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package role_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	. "go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/blob/mem"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/xslices"
)

// isSystemUser is the predicate, which Configurator.RoleManagement passes to NewUseCases.
func isSystemUser(subject permission.Auditable) bool {
	usr, ok := subject.(user.Subject)
	return ok && user.IsSU(usr)
}

// allRights passes every permission check, thus it is stronger than any user or token can ever be, the instance
// owner with all nago.* permissions included. It is not the system user.
type allRights struct{}

func (allRights) Audit(permission.ID) error        { return nil }
func (allRights) HasPermission(permission.ID) bool { return true }

const (
	testManager  = "test.module"
	otherManager = "other.module"

	// testResource is a namespace, on whose instances a role may hold a permission, like the resources of the
	// generic ReBAC editor.
	testResource rebac.Namespace = "test.resource"
)

type managedFixture struct {
	uc        UseCases
	rdb       *rebac.DB
	roleStore *countingStore
	rdbStore  *countingStore
}

// newManagedFixture wires the use cases like newTestUseCases, additionally with groups as members, permissions on
// single resources and permissions on a role as a resource, and with observable stores.
func newManagedFixture(t *testing.T) managedFixture {
	t.Helper()

	f := managedFixture{
		roleStore: &countingStore{Store: mem.NewBlobStore(string(Namespace))},
		rdbStore:  &countingStore{Store: mem.NewBlobStore("rebac")},
	}

	rdb, err := rebac.NewDB(f.rdbStore)
	if err != nil {
		t.Fatalf("cannot create rebac db: %v", err)
	}

	for perm := range permission.All() {
		rdb.RegisterStaticRule(rebac.StaticRule{Source: Namespace, Relation: rebac.Relation(perm.ID), Target: rebac.Global})
	}

	rdb.RegisterStaticRule(rebac.StaticRule{Source: Namespace, Relation: rebac.Member, Target: user.Namespace})
	rdb.RegisterStaticRule(rebac.StaticRule{Source: Namespace, Relation: rebac.Member, Target: group.Namespace})
	rdb.RegisterStaticRule(rebac.StaticRule{Source: Namespace, Relation: rebac.Relation(PermFindAll), Target: testResource})
	rdb.RegisterStaticRule(rebac.StaticRule{Source: user.Namespace, Relation: rebac.Relation(PermFindByID), Target: Namespace})

	f.rdb = rdb
	repo := Repository(json.NewSloppyJSONRepository[Role, ID](f.roleStore))
	f.uc = NewUseCases(repo, events.NewEventBus(), rdb, isSystemUser)

	return f
}

func (f managedFixture) put(t *testing.T, triple rebac.Triple) {
	t.Helper()
	if err := f.rdb.Put(triple); err != nil {
		t.Fatalf("cannot put %v: %v", triple, err)
	}
}

func roleEntity(id ID) rebac.Entity {
	return rebac.Entity{Namespace: Namespace, Instance: rebac.Instance(id)}
}

var (
	lea      = rebac.Entity{Namespace: user.Namespace, Instance: "lea"}
	vertrieb = rebac.Entity{Namespace: group.Namespace, Instance: "vertrieb"}
	global   = rebac.Entity{Namespace: rebac.Global, Instance: rebac.AllInstances}
	resource = rebac.Entity{Namespace: testResource, Instance: "doc-1"}
)

// addMembers gives the role the user lea and the group vertrieb.
func (f managedFixture) addMembers(t *testing.T, id ID) {
	t.Helper()
	f.put(t, rebac.Triple{Source: roleEntity(id), Relation: rebac.Member, Target: lea})
	f.put(t, rebac.Triple{Source: roleEntity(id), Relation: rebac.Member, Target: vertrieb})
}

// addGrants gives the role a global permission and a permission on a single resource, written directly into the
// ReBAC database, as the generic ReBAC editor would do it.
func (f managedFixture) addGrants(t *testing.T, id ID) {
	t.Helper()
	f.put(t, rebac.Triple{Source: roleEntity(id), Relation: rebac.Relation(user.PermFindAll), Target: global})
	f.put(t, rebac.Triple{Source: roleEntity(id), Relation: rebac.Relation(PermFindAll), Target: resource})
}

// addTargetSide gives lea a permission on the role as a resource, i.e. a triple with the role as target.
func (f managedFixture) addTargetSide(t *testing.T, id ID) {
	t.Helper()
	f.put(t, rebac.Triple{Source: lea, Relation: rebac.Relation(PermFindByID), Target: roleEntity(id)})
}

func (f managedFixture) ordinary(t *testing.T, id ID) {
	t.Helper()
	if _, err := f.uc.Upsert(user.SU(), Role{ID: id, Name: "MA", Description: "von Hand"}); err != nil {
		t.Fatalf("cannot create ordinary role: %v", err)
	}

	if err := f.uc.UpdatePermissions(user.SU(), id, []permission.ID{user.PermFindAll}); err != nil {
		t.Fatalf("cannot grant: %v", err)
	}

	f.put(t, rebac.Triple{Source: roleEntity(id), Relation: rebac.Relation(PermFindAll), Target: resource})
	f.addMembers(t, id)
	f.addTargetSide(t, id)
}

func (f managedFixture) managed(t *testing.T, manager string, id ID) {
	t.Helper()
	if _, err := f.uc.DeclareManaged(user.SU(), manager, Role{ID: id, Name: "Verwaltet", Description: "vom Modul"}); err != nil {
		t.Fatalf("cannot declare managed role: %v", err)
	}

	f.addMembers(t, id)
	f.addTargetSide(t, id)
}

func (f managedFixture) system(t *testing.T, id ID) {
	t.Helper()
	if _, err := f.uc.Upsert(user.SU(), Role{ID: id, Name: "System", System: true}); err != nil {
		t.Fatalf("cannot create system role: %v", err)
	}

	if err := f.uc.UpsertPermissions(user.SU(), id, []permission.ID{user.PermFindAll}); err != nil {
		t.Fatalf("cannot grant: %v", err)
	}

	f.addMembers(t, id)
}

// find reads the role from the repository through the use case of the system user.
func (f managedFixture) find(t *testing.T, id ID) (Role, bool) {
	t.Helper()
	opt, err := f.uc.FindByID(user.SU(), id)
	if err != nil {
		t.Fatalf("cannot find role: %v", err)
	}

	return opt.UnwrapOr(Role{}), opt.IsSome()
}

// triples returns every triple with the role as source or as target, as read from the ReBAC database.
func (f managedFixture) triples(t *testing.T, id ID) []rebac.Triple {
	t.Helper()

	src, err := xslices.Collect2(f.rdb.Query(rebac.Select().Where().Source().Is(Namespace, rebac.Instance(id))))
	if err != nil {
		t.Fatal(err)
	}

	tgt, err := xslices.Collect2(f.rdb.Query(rebac.Select().Where().Target().Is(Namespace, rebac.Instance(id))))
	if err != nil {
		t.Fatal(err)
	}

	res := append(src, tgt...)
	slices.SortFunc(res, func(a, b rebac.Triple) int {
		return cmp.Compare(fmt.Sprint(a), fmt.Sprint(b))
	})

	return res
}

// grants returns the triples with the role as source except memberships, i.e. its permissions.
func (f managedFixture) grants(t *testing.T, id ID) []rebac.Triple {
	t.Helper()
	var res []rebac.Triple
	for _, triple := range f.triples(t, id) {
		if triple.Source == roleEntity(id) && triple.Relation != rebac.Member {
			res = append(res, triple)
		}
	}

	return res
}

// members returns the members of the role.
func (f managedFixture) members(t *testing.T, id ID) []rebac.Entity {
	t.Helper()
	var res []rebac.Entity
	for _, triple := range f.triples(t, id) {
		if triple.Source == roleEntity(id) && triple.Relation == rebac.Member {
			res = append(res, triple.Target)
		}
	}

	return res
}

// state is everything a use case could change about a role.
type state struct {
	role    Role
	exists  bool
	triples []rebac.Triple
}

func (f managedFixture) state(t *testing.T, id ID) state {
	t.Helper()
	r, ok := f.find(t, id)
	return state{role: r, exists: ok, triples: f.triples(t, id)}
}

func (s state) equal(o state) bool {
	return s.role == o.role && s.exists == o.exists && slices.Equal(s.triples, o.triples)
}

// TestManagedRoleRefusesRegularUseCases: every regular use case refuses to change a managed role, for a subject
// with every permission as well as for the system user, and leaves the role with its members as it was. The very
// same call on an ordinary role takes effect, so the refusal stems from the flag and not from the call.
func TestManagedRoleRefusesRegularUseCases(t *testing.T) {
	type action struct {
		name string
		do   func(uc UseCases, s permission.Auditable, current Role) error
		took func(t *testing.T, f managedFixture, id ID) bool
	}

	renamed := func(t *testing.T, f managedFixture, id ID) bool {
		r, _ := f.find(t, id)
		return r.Name == "Umbenannt"
	}

	actions := []action{
		{
			name: "Update renames",
			do: func(uc UseCases, s permission.Auditable, current Role) error {
				current.Name = "Umbenannt"
				return uc.Update(s, current)
			},
			took: renamed,
		},
		{
			name: "Update describes",
			do: func(uc UseCases, s permission.Auditable, current Role) error {
				current.Description = "neu beschrieben"
				return uc.Update(s, current)
			},
			took: func(t *testing.T, f managedFixture, id ID) bool {
				r, _ := f.find(t, id)
				return r.Description == "neu beschrieben"
			},
		},
		{
			name: "Upsert renames",
			do: func(uc UseCases, s permission.Auditable, current Role) error {
				current.Name = "Umbenannt"
				_, err := uc.Upsert(s, current)
				return err
			},
			took: renamed,
		},
		{
			name: "Delete",
			do: func(uc UseCases, s permission.Auditable, current Role) error {
				return uc.Delete(s, current.ID)
			},
			took: func(t *testing.T, f managedFixture, id ID) bool {
				_, ok := f.find(t, id)
				return !ok
			},
		},
		{
			name: "UpdatePermissions replaces the permissions",
			do: func(uc UseCases, s permission.Auditable, current Role) error {
				return uc.UpdatePermissions(s, current.ID, []permission.ID{PermDelete})
			},
			took: func(t *testing.T, f managedFixture, id ID) bool {
				return slices.Equal(permissionsOf(t, f.rdb, id), []permission.ID{PermDelete})
			},
		},
		{
			name: "UpsertPermissions adds a permission",
			do: func(uc UseCases, s permission.Auditable, current Role) error {
				return uc.UpsertPermissions(s, current.ID, []permission.ID{PermDelete})
			},
			took: func(t *testing.T, f managedFixture, id ID) bool {
				return slices.Contains(permissionsOf(t, f.rdb, id), PermDelete)
			},
		},
	}

	subjects := []struct {
		name    string
		subject permission.Auditable
	}{
		{"every permission", allRights{}},
		{"system user", user.SU()},
	}

	for _, a := range actions {
		for _, s := range subjects {
			t.Run(a.name+"/"+s.name+"/managed role refused", func(t *testing.T) {
				f := newManagedFixture(t)
				const id ID = "g"
				f.managed(t, testManager, id)

				before := f.state(t, id)
				err := a.do(f.uc, s.subject, before.role)
				if !errors.Is(err, ErrManagedRole) {
					t.Fatalf("expected ErrManagedRole, got %v", err)
				}

				if after := f.state(t, id); !after.equal(before) {
					t.Fatalf("the managed role changed:\nbefore %+v\nafter  %+v", before, after)
				}
			})

			t.Run(a.name+"/"+s.name+"/ordinary role succeeds", func(t *testing.T) {
				f := newManagedFixture(t)
				const id ID = "r"
				f.ordinary(t, id)

				current, _ := f.find(t, id)
				if err := a.do(f.uc, s.subject, current); err != nil {
					t.Fatalf("expected success, got %v", err)
				}

				if !a.took(t, f, id) {
					t.Fatal("the call succeeded without effect")
				}
			})
		}
	}
}

// TestManagedFlagNotSettableByRegularUseCases: the flag can neither be removed from a managed role nor put on
// another role through the regular use cases, like the System flag through Update.
func TestManagedFlagNotSettableByRegularUseCases(t *testing.T) {
	cases := []struct {
		name        string
		seed        func(t *testing.T, f managedFixture, id ID)
		do          func(uc UseCases, id ID) error
		wantErr     error
		wantManaged string
	}{
		{
			name: "Update clears the flag of a managed role",
			seed: func(t *testing.T, f managedFixture, id ID) { f.managed(t, testManager, id) },
			do: func(uc UseCases, id ID) error {
				return uc.Update(allRights{}, Role{ID: id, Name: "Verwaltet", Description: "vom Modul"})
			},
			wantErr:     ErrManagedRole,
			wantManaged: testManager,
		},
		{
			name: "Update hands a managed role to another module",
			seed: func(t *testing.T, f managedFixture, id ID) { f.managed(t, testManager, id) },
			do: func(uc UseCases, id ID) error {
				return uc.Update(allRights{}, Role{ID: id, Name: "Verwaltet", Description: "vom Modul", Managed: otherManager})
			},
			wantErr:     ErrManagedRole,
			wantManaged: testManager,
		},
		{
			name: "Upsert clears the flag of a managed role",
			seed: func(t *testing.T, f managedFixture, id ID) { f.managed(t, testManager, id) },
			do: func(uc UseCases, id ID) error {
				_, err := uc.Upsert(allRights{}, Role{ID: id, Name: "Verwaltet", Description: "vom Modul"})
				return err
			},
			wantErr:     ErrManagedRole,
			wantManaged: testManager,
		},
		{
			name: "Update sets the flag on an ordinary role",
			seed: func(t *testing.T, f managedFixture, id ID) { f.ordinary(t, id) },
			do: func(uc UseCases, id ID) error {
				return uc.Update(allRights{}, Role{ID: id, Name: "MA", Managed: testManager})
			},
			wantManaged: "",
		},
		{
			name: "Upsert sets the flag on an ordinary role",
			seed: func(t *testing.T, f managedFixture, id ID) { f.ordinary(t, id) },
			do: func(uc UseCases, id ID) error {
				_, err := uc.Upsert(allRights{}, Role{ID: id, Name: "MA", Managed: testManager})
				return err
			},
			wantManaged: "",
		},
		{
			name: "Upsert creates a role with the flag",
			seed: func(t *testing.T, f managedFixture, id ID) {},
			do: func(uc UseCases, id ID) error {
				_, err := uc.Upsert(allRights{}, Role{ID: id, Name: "Neu", Managed: testManager})
				return err
			},
			wantManaged: "",
		},
		{
			name: "Create creates a role with the flag",
			seed: func(t *testing.T, f managedFixture, id ID) {},
			do: func(uc UseCases, id ID) error {
				_, err := uc.Create(allRights{}, Role{ID: id, Name: "Neu", Managed: testManager})
				return err
			},
			wantManaged: "",
		},
		{
			name: "Update creates a role with the flag",
			seed: func(t *testing.T, f managedFixture, id ID) {},
			do: func(uc UseCases, id ID) error {
				return uc.Update(allRights{}, Role{ID: id, Name: "Neu", Managed: testManager})
			},
			wantManaged: "",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newManagedFixture(t)
			const id ID = "x"
			c.seed(t, f, id)

			err := c.do(f.uc, id)
			switch {
			case c.wantErr == nil && err != nil:
				t.Fatalf("expected success, got %v", err)
			case c.wantErr != nil && !errors.Is(err, c.wantErr):
				t.Fatalf("expected %v, got %v", c.wantErr, err)
			}

			r, ok := f.find(t, id)
			if !ok {
				t.Fatal("the role does not exist")
			}

			if r.Managed != c.wantManaged {
				t.Fatalf("expected managed %q, got %q", c.wantManaged, r.Managed)
			}
		})
	}
}

// TestDeclareManaged covers every starting point of a declaration: no role, a role of the same module, an ordinary
// role and a role, which must not be taken over.
func TestDeclareManaged(t *testing.T) {
	const id ID = "mitarbeitende"
	declared := Role{ID: id, Name: "Mitarbeitende", Description: "alle Beschäftigten"}
	want := Role{ID: id, Name: "Mitarbeitende", Description: "alle Beschäftigten", Managed: testManager}
	targetSide := rebac.Triple{Source: lea, Relation: rebac.Relation(PermFindByID), Target: roleEntity(id)}

	cases := []struct {
		name        string
		seed        func(t *testing.T, f managedFixture)
		wantChange  ManagedChange
		wantErr     error
		wantMembers []rebac.Entity
		wantTarget  []rebac.Triple
	}{
		{
			name:       "no role and nothing left behind: created empty",
			seed:       func(t *testing.T, f managedFixture) {},
			wantChange: ManagedCreated,
		},
		{
			name: "no role, but triples left behind on both sides: created empty",
			seed: func(t *testing.T, f managedFixture) {
				f.addMembers(t, id)
				f.addGrants(t, id)
				f.addTargetSide(t, id)
			},
			wantChange: ManagedCreated,
		},
		{
			name: "managed by the module with other wording: aligned, members kept",
			seed: func(t *testing.T, f managedFixture) {
				f.managed(t, testManager, id)
			},
			wantChange:  ManagedAligned,
			wantMembers: []rebac.Entity{vertrieb, lea},
			wantTarget:  []rebac.Triple{targetSide},
		},
		{
			name: "managed by the module with a stray permission: aligned, permission revoked, members kept",
			seed: func(t *testing.T, f managedFixture) {
				if _, err := f.uc.DeclareManaged(user.SU(), testManager, declared); err != nil {
					t.Fatal(err)
				}
				f.addMembers(t, id)
				f.addGrants(t, id)
			},
			wantChange:  ManagedAligned,
			wantMembers: []rebac.Entity{vertrieb, lea},
		},
		{
			name: "ordinary role with permissions, a user and a group: adopted, permissions revoked, members kept",
			seed: func(t *testing.T, f managedFixture) {
				f.ordinary(t, id)
			},
			wantChange:  ManagedAdopted,
			wantMembers: []rebac.Entity{vertrieb, lea},
			wantTarget:  []rebac.Triple{targetSide},
		},
		{
			name:    "system role: refused without effect",
			seed:    func(t *testing.T, f managedFixture) { f.system(t, id) },
			wantErr: ErrManagedRoleConflict,
		},
		{
			name:    "role of another module: refused without effect",
			seed:    func(t *testing.T, f managedFixture) { f.managed(t, otherManager, id) },
			wantErr: ErrManagedRoleConflict,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newManagedFixture(t)
			c.seed(t, f)
			before := f.state(t, id)

			change, err := f.uc.DeclareManaged(user.SU(), testManager, declared)

			if c.wantErr != nil {
				if !errors.Is(err, c.wantErr) {
					t.Fatalf("expected %v, got %v", c.wantErr, err)
				}

				if !strings.Contains(err.Error(), string(id)) {
					t.Errorf("the message does not name the id: %q", err.Error())
				}

				if after := f.state(t, id); !after.equal(before) {
					t.Fatalf("the role changed:\nbefore %+v\nafter  %+v", before, after)
				}

				return
			}

			if err != nil {
				t.Fatalf("cannot declare: %v", err)
			}

			if change != c.wantChange {
				t.Errorf("expected %v, got %v", c.wantChange, change)
			}

			if r, _ := f.find(t, id); r != want {
				t.Errorf("expected role %+v, got %+v", want, r)
			}

			if g := f.grants(t, id); len(g) != 0 {
				t.Errorf("the managed role holds permissions: %v", g)
			}

			if m := f.members(t, id); !slices.Equal(m, c.wantMembers) {
				t.Errorf("expected members %v, got %v", c.wantMembers, m)
			}

			var target []rebac.Triple
			for _, triple := range f.triples(t, id) {
				if triple.Target == roleEntity(id) {
					target = append(target, triple)
				}
			}

			if !slices.Equal(target, c.wantTarget) {
				t.Errorf("expected triples with the role as target %v, got %v", c.wantTarget, target)
			}
		})
	}
}

// TestDeclareManagedUnchangedWritesNothing: a declaration on every start costs no write, if nothing differs. The
// counterpart shows that the counters see the write of an alignment.
func TestDeclareManagedUnchangedWritesNothing(t *testing.T) {
	cases := []struct {
		name       string
		declared   Role
		wantChange ManagedChange
		wantWrites bool
	}{
		{"same wording", Role{ID: "g", Name: "Verwaltet", Description: "vom Modul"}, ManagedUnchanged, false},
		{"other name", Role{ID: "g", Name: "Umbenannt", Description: "vom Modul"}, ManagedAligned, true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newManagedFixture(t)
			f.managed(t, testManager, "g")
			f.roleStore.writes, f.roleStore.deletes, f.rdbStore.writes, f.rdbStore.deletes = 0, 0, 0, 0

			change, err := f.uc.DeclareManaged(user.SU(), testManager, c.declared)
			if err != nil {
				t.Fatal(err)
			}

			if change != c.wantChange {
				t.Errorf("expected %v, got %v", c.wantChange, change)
			}

			wrote := f.roleStore.writes+f.roleStore.deletes+f.rdbStore.writes+f.rdbStore.deletes > 0
			if wrote != c.wantWrites {
				t.Errorf("expected writes %v, got role store %d/%d, rebac %d/%d", c.wantWrites, f.roleStore.writes, f.roleStore.deletes, f.rdbStore.writes, f.rdbStore.deletes)
			}
		})
	}
}

// TestDeleteManaged: the module deletes its own role with every triple, and nothing else.
func TestDeleteManaged(t *testing.T) {
	const id ID = "g"

	cases := []struct {
		name    string
		seed    func(t *testing.T, f managedFixture)
		wantErr error
		gone    bool
	}{
		{"role of the module: deleted with all triples", func(t *testing.T, f managedFixture) { f.managed(t, testManager, id) }, nil, true},
		{"no role: nothing to do", func(t *testing.T, f managedFixture) {}, nil, true},
		{"ordinary role: refused without effect", func(t *testing.T, f managedFixture) { f.ordinary(t, id) }, ErrManagedRoleConflict, false},
		{"system role: refused without effect", func(t *testing.T, f managedFixture) { f.system(t, id) }, ErrManagedRoleConflict, false},
		{"role of another module: refused without effect", func(t *testing.T, f managedFixture) { f.managed(t, otherManager, id) }, ErrManagedRoleConflict, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newManagedFixture(t)
			c.seed(t, f)
			before := f.state(t, id)

			err := f.uc.DeleteManaged(user.SU(), testManager, id)
			if c.wantErr != nil {
				if !errors.Is(err, c.wantErr) {
					t.Fatalf("expected %v, got %v", c.wantErr, err)
				}

				if !strings.Contains(err.Error(), string(id)) {
					t.Errorf("the message does not name the id: %q", err.Error())
				}

				if after := f.state(t, id); !after.equal(before) {
					t.Fatalf("the role changed:\nbefore %+v\nafter  %+v", before, after)
				}

				return
			}

			if err != nil {
				t.Fatalf("cannot delete: %v", err)
			}

			if after := f.state(t, id); after.exists || len(after.triples) != 0 {
				t.Fatalf("expected no role and no triples, got %+v", after)
			}
		})
	}
}

// TestFindAllManaged lists exactly the roles of the given module.
func TestFindAllManaged(t *testing.T) {
	f := newManagedFixture(t)
	f.managed(t, testManager, "a")
	f.managed(t, testManager, "b")
	f.managed(t, otherManager, "c")
	f.ordinary(t, "d")
	f.system(t, "e")

	cases := []struct {
		manager string
		want    []ID
	}{
		{testManager, []ID{"a", "b"}},
		{otherManager, []ID{"c"}},
		{"", nil},
	}

	for _, c := range cases {
		t.Run(c.manager, func(t *testing.T) {
			var got []ID
			for r, err := range f.uc.FindAllManaged(user.SU(), c.manager) {
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, r.ID)
			}

			slices.Sort(got)
			if !slices.Equal(got, c.want) {
				t.Fatalf("expected %v, got %v", c.want, got)
			}
		})
	}
}

// TestManagedUseCasesOnlyForSystemUser: no subject except the system user reaches the use cases for managed roles,
// not even one with every permission. The rows with the system user show, that the same call takes effect.
func TestManagedUseCasesOnlyForSystemUser(t *testing.T) {
	type op struct {
		name string
		seed func(t *testing.T, f managedFixture)
		do   func(uc UseCases, s permission.Auditable) error
		took func(t *testing.T, f managedFixture) bool
	}

	var listed []ID // what FindAllManaged returned in the current row

	ops := []op{
		{
			name: "DeclareManaged creates",
			seed: func(t *testing.T, f managedFixture) {},
			do: func(uc UseCases, s permission.Auditable) error {
				_, err := uc.DeclareManaged(s, testManager, Role{ID: "g", Name: "Neu"})
				return err
			},
			took: func(t *testing.T, f managedFixture) bool { _, ok := f.find(t, "g"); return ok },
		},
		{
			name: "DeclareManaged renames",
			seed: func(t *testing.T, f managedFixture) { f.managed(t, testManager, "g") },
			do: func(uc UseCases, s permission.Auditable) error {
				_, err := uc.DeclareManaged(s, testManager, Role{ID: "g", Name: "Umbenannt"})
				return err
			},
			took: func(t *testing.T, f managedFixture) bool { r, _ := f.find(t, "g"); return r.Name == "Umbenannt" },
		},
		{
			name: "DeclareManaged adopts",
			seed: func(t *testing.T, f managedFixture) { f.ordinary(t, "g") },
			do: func(uc UseCases, s permission.Auditable) error {
				_, err := uc.DeclareManaged(s, testManager, Role{ID: "g", Name: "Übernommen"})
				return err
			},
			took: func(t *testing.T, f managedFixture) bool { r, _ := f.find(t, "g"); return r.IsManaged() },
		},
		{
			name: "DeleteManaged",
			seed: func(t *testing.T, f managedFixture) { f.managed(t, testManager, "g") },
			do:   func(uc UseCases, s permission.Auditable) error { return uc.DeleteManaged(s, testManager, "g") },
			took: func(t *testing.T, f managedFixture) bool { _, ok := f.find(t, "g"); return !ok },
		},
		{
			name: "FindAllManaged",
			seed: func(t *testing.T, f managedFixture) { f.managed(t, testManager, "g") },
			do: func(uc UseCases, s permission.Auditable) error {
				listed = nil
				for r, err := range uc.FindAllManaged(s, testManager) {
					if err != nil {
						return err
					}
					listed = append(listed, r.ID)
				}
				return nil
			},
			took: func(t *testing.T, f managedFixture) bool { return slices.Equal(listed, []ID{"g"}) },
		},
	}

	subjects := []struct {
		name    string
		subject permission.Auditable
		allowed bool
	}{
		{"every permission", allRights{}, false},
		{"system user wrapped by another type", wrappedSU{user.SU()}, false},
		{"system user", user.SU(), true},
	}

	for _, o := range ops {
		for _, s := range subjects {
			t.Run(o.name+"/"+s.name, func(t *testing.T) {
				f := newManagedFixture(t)
				o.seed(t, f)
				before := f.state(t, "g")

				err := o.do(f.uc, s.subject)
				if s.allowed {
					if err != nil {
						t.Fatalf("expected success, got %v", err)
					}

					if !o.took(t, f) {
						t.Fatal("the call succeeded without effect")
					}

					return
				}

				if err == nil {
					t.Fatal("expected a refusal")
				}

				if after := f.state(t, "g"); !after.equal(before) {
					t.Fatalf("the role changed:\nbefore %+v\nafter  %+v", before, after)
				}
			})
		}
	}
}

// wrappedSU embeds the system user, like a decorator in an application would do it. It has the very same
// permissions, but it is another subject.
type wrappedSU struct {
	user.Subject
}

// TestDeclareManagedExcludesUpdatePermissions forces UpdatePermissions to start while an adoption is in the middle
// of its work, i.e. after it has checked the role and before it has saved the flag. UpdatePermissions must not
// interleave: it waits and then refuses the managed role, which therefore ends up without the permission.
//
// The adoption is held inside its critical section by a store, which blocks the save of the flag. A missing lock is
// only caught if UpdatePermissions gets past its check before the adoption is released; the correct implementation
// passes regardless of scheduling.
func TestDeclareManagedExcludesUpdatePermissions(t *testing.T) {
	gate := &gateStore{countingStore: countingStore{Store: mem.NewBlobStore(string(Namespace))}}
	rdb, err := rebac.NewDB(mem.NewBlobStore("rebac"))
	if err != nil {
		t.Fatal(err)
	}

	for perm := range permission.All() {
		rdb.RegisterStaticRule(rebac.StaticRule{Source: Namespace, Relation: rebac.Relation(perm.ID), Target: rebac.Global})
	}

	uc := NewUseCases(Repository(json.NewSloppyJSONRepository[Role, ID](gate)), events.NewEventBus(), rdb, isSystemUser)

	const id ID = "r"
	if _, err := uc.Upsert(user.SU(), Role{ID: id, Name: "MA"}); err != nil {
		t.Fatal(err)
	}

	gate.arm()

	declared := make(chan error, 1)
	go func() {
		_, err := uc.DeclareManaged(user.SU(), testManager, Role{ID: id, Name: "Mitarbeitende"})
		declared <- err
	}()

	<-gate.reached

	audited := make(chan struct{})
	updated := make(chan error, 1)
	go func() {
		updated <- uc.UpdatePermissions(signalingSubject{audited}, id, []permission.ID{PermDelete})
	}()

	<-audited
	close(gate.release)

	if err := <-declared; err != nil {
		t.Fatalf("cannot declare: %v", err)
	}

	if err := <-updated; !errors.Is(err, ErrManagedRole) {
		t.Fatalf("expected UpdatePermissions to wait and refuse the managed role, got %v", err)
	}

	if got := permissionsOf(t, rdb, id); len(got) != 0 {
		t.Fatalf("the managed role holds permissions: %v", got)
	}
}

// gateStore blocks the first write after arm until release is closed.
type gateStore struct {
	countingStore
	armed   bool
	reached chan struct{}
	release chan struct{}
}

func (s *gateStore) arm() {
	s.armed = true
	s.reached = make(chan struct{})
	s.release = make(chan struct{})
}

func (s *gateStore) NewWriter(ctx context.Context, key string) (io.WriteCloser, error) {
	if s.armed {
		s.armed = false
		close(s.reached)
		<-s.release
	}

	return s.countingStore.NewWriter(ctx, key)
}

// signalingSubject has every permission and signals its first permission check, which a use case performs before
// it takes its lock.
type signalingSubject struct {
	audited chan struct{}
}

func (s signalingSubject) Audit(permission.ID) error {
	close(s.audited)
	return nil
}

func (s signalingSubject) HasPermission(permission.ID) bool { return true }
