// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package role

import (
	"fmt"
	"iter"
	"sync"

	"github.com/worldiety/i18n"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"golang.org/x/text/language"
)

var (
	StrResName = i18n.MustString("nago.role.resources.name", i18n.Values{language.German: "Rollen", language.English: "Roles"})
	StrResDesc = i18n.MustString("nago.role.resources.desc", i18n.Values{language.German: "Rollen und assoziierte Berechtigungen.", language.English: "Roles and associated permissions."})

	StrLabelSystem  = i18n.MustString("nago.role.label.system", i18n.Values{language.German: "Systemrolle", language.English: "System role"})
	StrLabelManaged = i18n.MustString("nago.role.label.managed", i18n.Values{language.German: "Verwaltet", language.English: "Managed"})
)

const Namespace rebac.Namespace = "nago.iam.role"

type ID string

type Role struct {
	ID          ID     `json:"id,omitempty" label:"nago.common.label.identifier"`
	Name        string `json:"name,omitempty" label:"nago.common.label.name"`
	Description string `json:"description,omitempty" label:"nago.common.label.description" lines:"3"`

	// System marks a role that is owned and maintained by the application itself, declared through
	// [Configurator.DeclareSystemRole]. Such a role exists so that an operator only has to assign it: its
	// permission set is part of the feature it belongs to, not a configuration decision.
	//
	// It may therefore neither be deleted nor have its permissions replaced (see [Delete] and
	// [UpdatePermissions]); assigning members is unaffected, since that is the entire point of the role.
	// The flag itself is owned by the declaration and cannot be set or cleared through [Update].
	System bool `json:"system,omitempty" label:"nago.role.label.system"`

	// Managed is the key of the module which owns and maintains this role, e.g. "wokoda.global_role", or empty
	// for an ordinary role. A module uses such a role to let the operator assign people and groups to something,
	// which the module itself defines: the role carries no permission of nago, it only tells the module who
	// holds it.
	//
	// Name, description, permissions and the existence of a managed role are therefore owned by the module.
	// Every regular use case refuses to change them for every subject, including the system user and a subject
	// with all permissions, and the flag itself can neither be set nor cleared through them. Only the use cases
	// [DeclareManaged] and [DeleteManaged] change a managed role, and they accept nothing but the system user.
	// Assigning members - users, groups or tokens - is unaffected.
	Managed string `json:"managed,omitempty" label:"nago.role.label.managed"`
}

// IsSystem reports whether this role is maintained by the application and thus protected against deletion and
// permission edits.
func (r Role) IsSystem() bool {
	return r.System
}

// IsManaged reports whether a module owns and maintains this role, see [Role.Managed].
func (r Role) IsManaged() bool {
	return r.Managed != ""
}

func (r Role) String() string {
	return r.Name
}

func (r Role) WithIdentity(id ID) Role {
	r.ID = id
	return r
}

func (r Role) Identity() ID {
	return r.ID
}

type Repository = data.Repository[Role, ID]

type FindByID func(subject permission.Auditable, id ID) (option.Opt[Role], error)
type FindAll func(subject permission.Auditable) iter.Seq2[Role, error]
type Create func(subject permission.Auditable, role Role) (ID, error)

// Upsert inserts or updates the given Role by ID. It only returns an error, if the permissions [PermUpdate] and
// [PermCreate] are not available or any other infrastructure error occurs.
type Upsert func(subject permission.Auditable, role Role) (ID, error)
type Update func(subject permission.Auditable, role Role) error
type Delete func(subject permission.Auditable, id ID) error

// FindMyRoles returns only those roles, in which the subject is a member.
type FindMyRoles func(subject permission.Auditable) iter.Seq2[Role, error]

// ListPermissions returns all permissions assigned to the given role.
type ListPermissions func(subject permission.Auditable, id ID) iter.Seq2[permission.ID, error]

// UpdatePermissions replaces all permissions assigned to the given role.
type UpdatePermissions func(subject permission.Auditable, id ID, permissions []permission.ID) error

// UpsertPermissions ensures that at least the given permissions are assigned to the role. Permissions the
// role already holds beyond the given ones are kept; nothing is ever revoked. When every given permission is
// already granted, no write is performed at all, which makes it cheap to call on every application start.
//
// This is the use case behind [Configurator.DeclareSystemRole]: a module declares the permissions its feature
// needs and stays indifferent to whatever else an operator has put into the role.
type UpsertPermissions func(subject permission.Auditable, id ID, permissions []permission.ID) error

// ManagedChange tells what [DeclareManaged] has done to the role.
type ManagedChange int

const (
	// ManagedCreated tells, that the role did not exist. It has been created without permissions and without
	// members, after every remaining triple with its id had been removed.
	ManagedCreated ManagedChange = iota + 1

	// ManagedAligned tells, that the role was already managed by the module and that its name, description or
	// a stray permission differed from the declaration. Name and description are now as declared, the role holds
	// no permission, and its members are unchanged.
	ManagedAligned

	// ManagedUnchanged tells, that the role was already managed by the module exactly as declared. Nothing has
	// been written.
	ManagedUnchanged

	// ManagedAdopted tells, that an ordinary role carried the id. It is now managed by the module, has the
	// declared name and description and no permission anymore, and its members - users, groups and tokens -
	// have been kept.
	ManagedAdopted
)

func (c ManagedChange) String() string {
	switch c {
	case ManagedCreated:
		return "created"
	case ManagedAligned:
		return "aligned"
	case ManagedUnchanged:
		return "unchanged"
	case ManagedAdopted:
		return "adopted"
	default:
		return fmt.Sprintf("ManagedChange(%d)", int(c))
	}
}

// DeclareManaged ensures that the role with the id of the given role exists, is managed by the module with the
// given key, has the name and description of the given role and holds no permission. Members are never added; see
// [ManagedChange] for what happens to an existing role. A system role or a role managed by another module is never
// taken over: the call fails with an error naming the id and changes nothing. Only the system user (user.SU) may
// call it; nago declares no permission for it, so no user and no token can ever be granted it.
type DeclareManaged func(subject permission.Auditable, manager string, role Role) (ManagedChange, error)

// DeleteManaged removes the role, which is managed by the module with the given key, together with every triple
// it takes part in, i.e. its memberships. A missing role is not an error. A role, which is not managed by that
// module, is refused and left unchanged. Only the system user (user.SU) may call it.
type DeleteManaged func(subject permission.Auditable, manager string, id ID) error

// FindAllManaged returns the roles managed by the module with the given key, e.g. to reconcile them on start. Only
// the system user (user.SU) may call it.
type FindAllManaged func(subject permission.Auditable, manager string) iter.Seq2[Role, error]

type UseCases struct {
	FindByID          FindByID
	FindAll           FindAll
	Create            Create
	Upsert            Upsert
	Update            Update
	Delete            Delete
	FindMyRoles       FindMyRoles
	ListPermissions   ListPermissions
	UpdatePermissions UpdatePermissions
	UpsertPermissions UpsertPermissions
	DeclareManaged    DeclareManaged
	DeleteManaged     DeleteManaged
	FindAllManaged    FindAllManaged
	Resources         rebac.Resources
}

// NewUseCases wires the use cases of roles. isSystem must report true for the system user (user.SU) and for
// nothing else; it decides who may call [DeclareManaged], [DeleteManaged] and [FindAllManaged]. It is passed in,
// because the user package depends on this one.
func NewUseCases(repo Repository, bus events.Bus, rdb *rebac.DB, isSystem func(subject permission.Auditable) bool) UseCases {
	// note, that we cannot refactor to use auth.Decorate the repo, due to bootstrapping and cycle problem

	if isSystem == nil {
		// without a way to recognize the system user, nobody may change a managed role
		isSystem = func(permission.Auditable) bool { return false }
	}

	// One mutex for every use case, which writes a role or its permissions: a check whether a role is a system
	// role or a managed one must not be overtaken by a declaration, which changes exactly that.
	var roleMutex sync.Mutex
	findByIdFn := NewFindByID(repo)
	findAllFn := NewFindAll(repo)
	createFn := NewCreate(&roleMutex, repo, bus)
	upsertFn := NewUpsert(&roleMutex, repo, bus)
	updateFn := NewUpdate(&roleMutex, repo, bus)
	deleteFn := NewDelete(&roleMutex, repo, bus, rdb)
	findMyRolesFn := NewFindMyRoles(repo)

	return UseCases{
		FindByID:          findByIdFn,
		FindAll:           findAllFn,
		Create:            createFn,
		Upsert:            upsertFn,
		Update:            updateFn,
		Delete:            deleteFn,
		FindMyRoles:       findMyRolesFn,
		ListPermissions:   NewListPermissions(rdb),
		UpdatePermissions: NewUpdatePermissions(&roleMutex, repo, rdb),
		UpsertPermissions: NewUpsertPermissions(&roleMutex, repo, rdb),
		DeclareManaged:    NewDeclareManaged(&roleMutex, repo, bus, rdb, isSystem),
		DeleteManaged:     NewDeleteManaged(&roleMutex, repo, bus, rdb, isSystem),
		FindAllManaged:    NewFindAllManaged(repo, isSystem),
		Resources:         rebac.NewRepositoryResources(StrResName, StrResDesc, repo),
	}
}
