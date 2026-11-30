// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package user

import (
	"fmt"
	"iter"
	"os"
	"slices"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/xslices"
)

// errProvisionedGroup is returned, if somebody tries to change the members of a provisioned group within nago.
var errProvisionedGroup = std.NewLocalizedError("Gruppe wird extern verwaltet", "Die Mitglieder dieser Gruppe werden über den Verzeichnisdienst verwaltet und lassen sich in nago nicht ändern.")

func NewListGroupMembers(rdb *rebac.DB) ListGroupMembers {
	return func(subject AuditableUser, gid group.ID) iter.Seq2[ID, error] {
		return func(yield func(ID, error) bool) {
			if err := subject.Audit(PermFindAll); err != nil {
				yield("", err)
				return
			}

			membersOf(rdb, group.Namespace, rebac.Instance(gid))(yield)
		}
	}
}

func NewAddGroupMembers(rdb *rebac.DB, users data.ReadRepository[User, ID], groups group.FindAll) AddGroupMembers {
	return func(subject AuditableUser, gid group.ID, uids []ID) error {
		if err := subject.Audit(PermUpdateOtherGroups); err != nil {
			return err
		}

		if err := checkGroupMembersEditable(groups, gid); err != nil {
			return err
		}

		if err := auditGroupRoles(subject, rdb, gid); err != nil {
			return err
		}

		for _, uid := range uids {
			if err := checkUserExists(users, uid); err != nil {
				return err
			}

			if err := rdb.Put(membership(group.Namespace, rebac.Instance(gid), Namespace, rebac.Instance(uid))); err != nil {
				return err
			}
		}

		return nil
	}
}

func NewRemoveGroupMembers(rdb *rebac.DB, groups group.FindAll) RemoveGroupMembers {
	return func(subject AuditableUser, gid group.ID, uids []ID) error {
		if err := subject.Audit(PermUpdateOtherGroups); err != nil {
			return err
		}

		if err := checkGroupMembersEditable(groups, gid); err != nil {
			return err
		}

		for _, uid := range uids {
			if err := rdb.Delete(membership(group.Namespace, rebac.Instance(gid), Namespace, rebac.Instance(uid))); err != nil {
				return err
			}
		}

		return nil
	}
}

func NewListRoleMembers(rdb *rebac.DB) ListRoleMembers {
	return func(subject AuditableUser, rid role.ID) iter.Seq2[ID, error] {
		return func(yield func(ID, error) bool) {
			if err := subject.Audit(PermFindAll); err != nil {
				yield("", err)
				return
			}

			membersOf(rdb, role.Namespace, rebac.Instance(rid))(yield)
		}
	}
}

func NewAddRoleMembers(rdb *rebac.DB, users data.ReadRepository[User, ID], roles data.ReadRepository[role.Role, role.ID]) AddRoleMembers {
	return func(subject AuditableUser, rid role.ID, uids []ID) error {
		if err := subject.Audit(PermUpdateOtherRoles); err != nil {
			return err
		}

		if err := checkRoleExists(roles, rid); err != nil {
			return err
		}

		for _, uid := range uids {
			if err := checkUserExists(users, uid); err != nil {
				return err
			}

			if err := rdb.Put(membership(role.Namespace, rebac.Instance(rid), Namespace, rebac.Instance(uid))); err != nil {
				return err
			}
		}

		return nil
	}
}

func NewRemoveRoleMembers(rdb *rebac.DB) RemoveRoleMembers {
	return func(subject AuditableUser, rid role.ID, uids []ID) error {
		if err := subject.Audit(PermUpdateOtherRoles); err != nil {
			return err
		}

		for _, uid := range uids {
			if err := rdb.Delete(membership(role.Namespace, rebac.Instance(rid), Namespace, rebac.Instance(uid))); err != nil {
				return err
			}
		}

		return nil
	}
}

func NewListInheritedRoleMembers(rdb *rebac.DB) ListInheritedRoleMembers {
	return func(subject AuditableUser, rid role.ID) iter.Seq2[InheritedMember, error] {
		return func(yield func(InheritedMember, error) bool) {
			if err := subject.Audit(PermFindAll); err != nil {
				yield(InheritedMember{}, err)
				return
			}

			for gid, err := range groupsOfRole(rdb, rid) {
				if err != nil {
					if !yield(InheritedMember{}, err) {
						return
					}

					continue
				}

				for uid, err := range membersOf(rdb, group.Namespace, rebac.Instance(gid)) {
					if !yield(InheritedMember{User: uid, Via: gid}, err) {
						return
					}
				}
			}
		}
	}
}

func NewListRoleGroups(rdb *rebac.DB) ListRoleGroups {
	return func(subject AuditableUser, rid role.ID) iter.Seq2[group.ID, error] {
		return func(yield func(group.ID, error) bool) {
			if err := subject.Audit(role.PermFindByID); err != nil {
				yield("", err)
				return
			}

			groupsOfRole(rdb, rid)(yield)
		}
	}
}

func NewUpdateRoleGroups(rdb *rebac.DB, roles data.ReadRepository[role.Role, role.ID], groups group.FindAll) UpdateRoleGroups {
	return func(subject AuditableUser, rid role.ID, gids []group.ID) error {
		if err := subject.Audit(PermUpdateOtherRoles); err != nil {
			return err
		}

		if err := checkRoleExists(roles, rid); err != nil {
			return err
		}

		for grp, err := range groups(SU()) {
			if err != nil {
				return err
			}

			triple := membership(role.Namespace, rebac.Instance(rid), group.Namespace, rebac.Instance(grp.ID))
			if slices.Contains(gids, grp.ID) {
				err = rdb.Put(triple)
			} else {
				err = rdb.Delete(triple)
			}

			if err != nil {
				return err
			}
		}

		return nil
	}
}

func NewListGroupRoles(rdb *rebac.DB) ListGroupRoles {
	return func(subject AuditableUser, gid group.ID) iter.Seq2[role.ID, error] {
		return func(yield func(role.ID, error) bool) {
			if err := subject.Audit(group.PermFindByID); err != nil {
				yield("", err)
				return
			}

			rids, err := rolesOfGroup(rdb, gid)
			if err != nil {
				yield("", err)
				return
			}

			for _, rid := range rids {
				if !yield(rid, nil) {
					return
				}
			}
		}
	}
}

func NewUpdateGroupRoles(rdb *rebac.DB, roles data.ReadRepository[role.Role, role.ID], groups group.FindAll) UpdateGroupRoles {
	return func(subject AuditableUser, gid group.ID, rids []role.ID) error {
		if err := subject.Audit(PermUpdateOtherRoles); err != nil {
			return err
		}

		if _, err := findGroup(groups, gid); err != nil {
			return err
		}

		for _, rid := range rids {
			if err := checkRoleExists(roles, rid); err != nil {
				return err
			}
		}

		// replace the roles to keep the correct semantics of this use case, but touch only the changed ones
		current, err := rolesOfGroup(rdb, gid)
		if err != nil {
			return err
		}

		for _, rid := range rids {
			if !slices.Contains(current, rid) {
				if err := rdb.Put(membership(role.Namespace, rebac.Instance(rid), group.Namespace, rebac.Instance(gid))); err != nil {
					return err
				}
			}
		}

		for _, rid := range current {
			if !slices.Contains(rids, rid) {
				if err := rdb.Delete(membership(role.Namespace, rebac.Instance(rid), group.Namespace, rebac.Instance(gid))); err != nil {
					return err
				}
			}
		}

		return nil
	}
}

func NewListInheritedRoles(rdb *rebac.DB) ListInheritedRoles {
	return func(subject AuditableUser, uid ID) iter.Seq2[role.Membership, error] {
		return func(yield func(role.Membership, error) bool) {
			if subject.ID() != uid && !subject.HasPermission(PermFindByID) {
				yield(role.Membership{}, PermissionDeniedError(PermFindByID))
				return
			}

			for m, err := range role.Memberships(rdb, rebac.Entity{Namespace: Namespace, Instance: rebac.Instance(uid)}) {
				if err == nil && !m.Inherited() {
					continue
				}

				if !yield(m, err) {
					return
				}
			}
		}
	}
}

// membership returns the triple, which makes the target a member of the source.
func membership(sourceNS rebac.Namespace, source rebac.Instance, targetNS rebac.Namespace, target rebac.Instance) rebac.Triple {
	return rebac.Triple{
		Source:   rebac.Entity{Namespace: sourceNS, Instance: source},
		Relation: rebac.Member,
		Target:   rebac.Entity{Namespace: targetNS, Instance: target},
	}
}

// membersOf returns the users, which are direct members of the given group or role. Like all queries here, it reads
// the result at once, because a query must not yield to a caller, which may query again, while it scans.
func membersOf(rdb *rebac.DB, ns rebac.Namespace, instance rebac.Instance) iter.Seq2[ID, error] {
	return func(yield func(ID, error) bool) {
		triples, err := xslices.Collect2(rdb.Query(rebac.Select().
			Where().Source().Is(ns, instance).
			Where().Relation().Has(rebac.Member).
			Where().Target().IsNamespace(Namespace),
		))
		if err != nil {
			yield("", err)
			return
		}

		for _, triple := range triples {
			if !yield(ID(triple.Target.Instance), nil) {
				return
			}
		}
	}
}

// groupsOfRole returns the groups, which are members of the role.
func groupsOfRole(rdb *rebac.DB, rid role.ID) iter.Seq2[group.ID, error] {
	return func(yield func(group.ID, error) bool) {
		triples, err := xslices.Collect2(rdb.Query(rebac.Select().
			Where().Source().Is(role.Namespace, rebac.Instance(rid)).
			Where().Relation().Has(rebac.Member).
			Where().Target().IsNamespace(group.Namespace),
		))
		if err != nil {
			yield("", err)
			return
		}

		for _, triple := range triples {
			if !yield(group.ID(triple.Target.Instance), nil) {
				return
			}
		}
	}
}

// rolesOfGroup returns the roles, which the group passes on to its members.
func rolesOfGroup(rdb *rebac.DB, gid group.ID) ([]role.ID, error) {
	triples, err := xslices.Collect2(rdb.Query(rebac.Select().
		Where().Source().IsNamespace(role.Namespace).
		Where().Relation().Has(rebac.Member).
		Where().Target().Is(group.Namespace, rebac.Instance(gid)),
	))
	if err != nil {
		return nil, err
	}

	res := make([]role.ID, 0, len(triples))
	for _, triple := range triples {
		res = append(res, role.ID(triple.Source.Instance))
	}

	return res, nil
}

// auditGroupRoles requires the permission to assign roles, if the group passes roles on to its members, because a
// new member of such a group gets these roles.
func auditGroupRoles(subject permission.Auditable, rdb *rebac.DB, gid group.ID) error {
	rids, err := rolesOfGroup(rdb, gid)
	if err != nil {
		return err
	}

	if len(rids) > 0 {
		return subject.Audit(PermUpdateOtherRoles)
	}

	return nil
}

func findGroup(groups group.FindAll, gid group.ID) (group.Group, error) {
	for grp, err := range groups(SU()) {
		if err != nil {
			return group.Group{}, err
		}

		if grp.ID == gid {
			return grp, nil
		}
	}

	return group.Group{}, fmt.Errorf("group %s: %w", gid, os.ErrNotExist)
}

func checkGroupMembersEditable(groups group.FindAll, gid group.ID) error {
	grp, err := findGroup(groups, gid)
	if err != nil {
		return err
	}

	if grp.Provisioned {
		return errProvisionedGroup
	}

	return nil
}

func checkRoleExists(roles data.ReadRepository[role.Role, role.ID], rid role.ID) error {
	optRole, err := roles.FindByID(rid)
	if err != nil {
		return err
	}

	if optRole.IsNone() {
		return fmt.Errorf("role %s: %w", rid, os.ErrNotExist)
	}

	return nil
}

func checkUserExists(users data.ReadRepository[User, ID], uid ID) error {
	optUsr, err := users.FindByID(uid)
	if err != nil {
		return err
	}

	if optUsr.IsNone() {
		return fmt.Errorf("user %s: %w", uid, os.ErrNotExist)
	}

	return nil
}
