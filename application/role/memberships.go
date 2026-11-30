// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package role

import (
	"iter"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/pkg/xslices"
)

// Membership tells, that a member has a role. Via is the group, by which the member inherits the role, or empty, if
// the role has been assigned to the member directly.
type Membership struct {
	Role ID
	Via  group.ID
}

// Inherited tells, if the member has the role by a group.
func (m Membership) Inherited() bool {
	return m.Via != ""
}

// Memberships returns the roles of the member: first the roles, which have been assigned to the member directly,
// and then the roles of every group, which the member belongs to. A member is a user, a token or anything else,
// which can be a member of groups and roles in the ReBAC system. A role, which the member has directly and by one
// or more groups, is returned once for each way. See [Of] for the distinct roles.
//
// The permissions of an inherited role are resolved by the rule, that a group has the relations of its roles,
// see Configurator.RDB.
func Memberships(rdb *rebac.DB, member rebac.Entity) iter.Seq2[Membership, error] {
	return func(yield func(Membership, error) bool) {
		res, err := collectMemberships(rdb, member)
		if err != nil {
			yield(Membership{}, err)
			return
		}

		for _, m := range res {
			if !yield(m, nil) {
				return
			}
		}
	}
}

// collectMemberships reads all memberships at once: a query must neither be entered recursively nor yield to a
// caller, which may query again, while it scans, otherwise a concurrent write deadlocks the database.
func collectMemberships(rdb *rebac.DB, member rebac.Entity) ([]Membership, error) {
	direct, err := rolesOf(rdb, member)
	if err != nil {
		return nil, err
	}

	var res []Membership
	for _, rid := range direct {
		res = append(res, Membership{Role: rid})
	}

	groups, err := xslices.Collect2(rdb.Query(rebac.Select().
		Where().Source().IsNamespace(group.Namespace).
		Where().Relation().Has(rebac.Member).
		Where().Target().Set(member),
	))
	if err != nil {
		return nil, err
	}

	for _, triple := range groups {
		rids, err := rolesOf(rdb, triple.Source)
		if err != nil {
			return nil, err
		}

		for _, rid := range rids {
			res = append(res, Membership{Role: rid, Via: group.ID(triple.Source.Instance)})
		}
	}

	return res, nil
}

// Of returns the distinct roles of the member, which it has directly or by its groups, see [Memberships].
func Of(rdb *rebac.DB, member rebac.Entity) iter.Seq2[ID, error] {
	return func(yield func(ID, error) bool) {
		seen := map[ID]struct{}{}
		for m, err := range Memberships(rdb, member) {
			if err != nil {
				if !yield("", err) {
					return
				}

				continue
			}

			if _, ok := seen[m.Role]; ok {
				continue
			}

			seen[m.Role] = struct{}{}
			if !yield(m.Role, nil) {
				return
			}
		}
	}
}

// HasMember tells, if the member has the role directly or by one of its groups.
func HasMember(rdb *rebac.DB, id ID, member rebac.Entity) (bool, error) {
	for m, err := range Memberships(rdb, member) {
		if err != nil {
			return false, err
		}

		if m.Role == id {
			return true, nil
		}
	}

	return false, nil
}

// rolesOf returns the roles, which have the given entity as a direct member.
func rolesOf(rdb *rebac.DB, member rebac.Entity) ([]ID, error) {
	triples, err := xslices.Collect2(rdb.Query(rebac.Select().
		Where().Source().IsNamespace(Namespace).
		Where().Relation().Has(rebac.Member).
		Where().Target().Set(member),
	))
	if err != nil {
		return nil, err
	}

	res := make([]ID, 0, len(triples))
	for _, triple := range triples {
		res = append(res, ID(triple.Source.Instance))
	}

	return res, nil
}
