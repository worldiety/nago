// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package group

import (
	"github.com/worldiety/i18n"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"golang.org/x/text/language"

	"iter"
	"sync"
)

const Namespace rebac.Namespace = "nago.iam.group"

var (
	StrResName = i18n.MustString("nago.group.resources.name", i18n.Values{language.German: "Gruppen", language.English: "Groups"})
	StrResDesc = i18n.MustString("nago.group.resources.desc", i18n.Values{language.German: "Gruppen und Mitgliedschaften.", language.English: "Groups and memberships."})
)

// ID of a Group.
type ID string

type Group struct {
	ID          ID     `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`

	// Provisioned marks a group, which an external directory like Microsoft Entra ID manages by SCIM. Its name and
	// its members are read-only within nago, its roles are not. The flag is set when the group is created and cannot
	// be changed through [Update].
	Provisioned bool `json:"provisioned,omitempty" visible:"false"`
}

func (r Group) WithIdentity(id ID) Group {
	r.ID = id
	return r
}

func (r Group) Identity() ID {
	return r.ID
}

func (r Group) String() string {
	if r.Name != "" {
		return r.Name
	}

	return string(r.ID)
}

type Repository = data.Repository[Group, ID]

// note, that we are in a bootstrapping condition here and cannot refer to auth/user.Source due to dep cycles, therefore we depend on the Auditable contract

type FindByID func(subject permission.Auditable, id ID) (option.Opt[Group], error)
type FindAll func(subject permission.Auditable) iter.Seq2[Group, error]
type Create func(subject permission.Auditable, group Group) (ID, error)

// Upsert inserts or updates the given Group by ID. It only returns an error, if the permissions [PermUpdate] and
// [PermCreate] are not available or any other infrastructure error occurs.
type Upsert func(subject permission.Auditable, group Group) (ID, error)

// Update saves the name and the description of the group. It keeps [Group.Provisioned] as stored.
type Update func(subject permission.Auditable, group Group) error
type Delete func(subject permission.Auditable, id ID) error

// FindMyGroups returns only those groups, in which the subject is a member.
type FindMyGroups func(subject permission.Auditable) iter.Seq2[Group, error]

type UseCases struct {
	FindByID     FindByID
	FindAll      FindAll
	Create       Create
	Upsert       Upsert
	Update       Update
	Delete       Delete
	FindMyGroups FindMyGroups
	Resources    rebac.Resources
}

// NewUseCases creates the use cases. The rdb removes the relations of a deleted group, it may be nil in tests.
func NewUseCases(bus events.Bus, repo Repository, rdb *rebac.DB) UseCases {
	var mutex sync.Mutex

	findByIdFn := NewFindByID(repo)
	findAllFn := NewFindAll(repo)
	createFn := NewCreate(&mutex, repo)
	upsertFn := NewUpsert(&mutex, bus, repo)
	updateFn := NewUpdate(&mutex, bus, repo)
	deleteFn := NewDelete(&mutex, bus, repo, rdb)
	findMyGroupsFn := NewFindMyGroups(repo)

	return UseCases{
		FindByID:     findByIdFn,
		FindAll:      findAllFn,
		Create:       createFn,
		Upsert:       upsertFn,
		Update:       updateFn,
		Delete:       deleteFn,
		FindMyGroups: findMyGroupsFn,
		Resources:    rebac.NewRepositoryResources(StrResName, StrResDesc, repo),
	}
}
