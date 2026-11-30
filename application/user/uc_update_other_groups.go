// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package user

import (
	"slices"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/rebac"
)

func NewUpdateOtherGroups(rdb *rebac.DB, allGroups group.FindAll) UpdateOtherGroups {
	return func(subject AuditableUser, id ID, groups []group.ID) error {
		if err := subject.Audit(PermUpdateOtherGroups); err != nil {
			return err
		}

		// replace all memberships to keep the correct semantics of this use case, except those of provisioned
		// groups: their members belong to the external directory, see [group.Group.Provisioned]
		for grp, err := range allGroups(SU()) {
			if err != nil {
				return err
			}

			if grp.Provisioned {
				continue
			}

			triple := rebac.Triple{
				Source: rebac.Entity{
					Namespace: group.Namespace,
					Instance:  rebac.Instance(grp.ID),
				},
				Relation: rebac.Member,
				Target: rebac.Entity{
					Namespace: Namespace,
					Instance:  rebac.Instance(id),
				},
			}

			if slices.Contains(groups, grp.ID) {
				// a new membership in a group with roles grants these roles
				if member, err := rdb.Contains(triple); err != nil {
					return err
				} else if !member {
					if err := auditGroupRoles(subject, rdb, grp.ID); err != nil {
						return err
					}
				}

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
