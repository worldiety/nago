// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"sync"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/application/user"
	pscim "go.wdy.de/nago/pkg/scim"
)

// CreateUser handles POST /Users. It takes over an existing account like the single sign-on does, see
// [user.FindProvisionable], or creates a new one.
type CreateUser func(subject permission.Auditable, res pscim.Resource) (pscim.Resource, error)

// FindUser handles GET /Users/{id}.
type FindUser func(subject permission.Auditable, id string) (pscim.Resource, error)

// ReplaceUser handles PUT /Users/{id}.
type ReplaceUser func(subject permission.Auditable, id string, res pscim.Resource) (pscim.Resource, error)

// PatchUser handles PATCH /Users/{id} in both dialects of Microsoft Entra ID.
type PatchUser func(subject permission.Auditable, id string, patch pscim.PatchRequest) (pscim.Resource, error)

// DeleteUser handles DELETE /Users/{id}. The account is not deleted at once, but released, disabled and marked for
// deletion after the period of the [Settings], see [user.Unprovision].
type DeleteUser func(subject permission.Auditable, id string) error

// ListUsers handles GET /Users.
type ListUsers func(subject permission.Auditable, query pscim.Query) (pscim.ListResponse, error)

// CreateGroup handles POST /Groups. The group is marked as [group.Group.Provisioned].
type CreateGroup func(subject permission.Auditable, res pscim.Resource) (pscim.Resource, error)

// FindGroup handles GET /Groups/{id}.
type FindGroup func(subject permission.Auditable, id string) (pscim.Resource, error)

// ReplaceGroup handles PUT /Groups/{id}.
type ReplaceGroup func(subject permission.Auditable, id string, res pscim.Resource) (pscim.Resource, error)

// PatchGroup handles PATCH /Groups/{id}.
type PatchGroup func(subject permission.Auditable, id string, patch pscim.PatchRequest) (pscim.Resource, error)

// DeleteGroup handles DELETE /Groups/{id}. It deletes the group and with it its memberships and roles.
type DeleteGroup func(subject permission.Auditable, id string) error

// ListGroups handles GET /Groups.
type ListGroups func(subject permission.Auditable, query pscim.Query) (pscim.ListResponse, error)

// Counts returns the number of provisioned accounts and groups.
type Counts func(subject permission.Auditable) (users int, groups int, err error)

// Deps are the dependencies of the use cases.
type Deps struct {
	Users             UserRepository
	Groups            GroupRepository
	LoadGlobal        settings.LoadGlobal
	FindProvisionable user.FindProvisionable
	Provision         user.Provision
	Unprovision       user.Unprovision
	FindUserByID      user.FindByID
	CreateGroup       group.Create
	UpdateGroup       group.Update
	DeleteGroup       group.Delete
	FindGroupByID     group.FindByID
	RDB               *rebac.DB
	Status            *Status
}

type UseCases struct {
	CreateUser   CreateUser
	FindUser     FindUser
	ReplaceUser  ReplaceUser
	PatchUser    PatchUser
	DeleteUser   DeleteUser
	ListUsers    ListUsers
	CreateGroup  CreateGroup
	FindGroup    FindGroup
	ReplaceGroup ReplaceGroup
	PatchGroup   PatchGroup
	DeleteGroup  DeleteGroup
	ListGroups   ListGroups
	Counts       Counts
	Status       *Status
}

func NewUseCases(deps Deps) UseCases {
	if deps.Status == nil {
		deps.Status = NewStatus()
	}

	// the directory sends requests one after another and partly in parallel, all writes are serialized
	var mutex sync.Mutex
	u := &users{deps: deps, mutex: &mutex}
	g := &groups{deps: deps, mutex: &mutex}

	return UseCases{
		CreateUser:   u.create,
		FindUser:     u.find,
		ReplaceUser:  u.replace,
		PatchUser:    u.patch,
		DeleteUser:   u.delete,
		ListUsers:    u.list,
		CreateGroup:  g.create,
		FindGroup:    g.find,
		ReplaceGroup: g.replace,
		PatchGroup:   g.patch,
		DeleteGroup:  g.delete,
		ListGroups:   g.list,
		Counts: func(subject permission.Auditable) (int, int, error) {
			if err := subject.Audit(PermProvision); err != nil {
				return 0, 0, err
			}

			nu, err := deps.Users.Count()
			if err != nil {
				return 0, 0, err
			}

			ng, err := deps.Groups.Count()
			return nu, ng, err
		},
		Status: deps.Status,
	}
}
