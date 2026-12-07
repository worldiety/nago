// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package role

import (
	"sync"

	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
)

func NewUpdatePermissions(mutex *sync.Mutex, repo Repository, rdb *rebac.DB) UpdatePermissions {
	return func(subject permission.Auditable, id ID, permissions []permission.ID) error {
		if err := subject.Audit(PermUpdate); err != nil {
			return err
		}

		// Without the lock, a role could be adopted by [DeclareManaged] between the check below and the writes,
		// and would end up as a managed role with permissions.
		mutex.Lock()
		defer mutex.Unlock()

		// The permission set of a system role is part of the feature that declared it. Replacing it here
		// would be undone on the next start, so it is refused outright rather than silently reverted later.
		optRole, err := repo.FindByID(id)
		if err != nil {
			return err
		}

		if optRole.IsSome() && optRole.Unwrap().IsSystem() {
			return errSystemRoleProtected(id)
		}

		// A managed role never holds a permission of nago, see [Role.Managed].
		if optRole.IsSome() && optRole.Unwrap().IsManaged() {
			return errManagedRoleProtected(id)
		}

		// remove all perms
		for perm := range permission.All() {
			err := rdb.Delete(rebac.Triple{
				Source: rebac.Entity{
					Namespace: Namespace,
					Instance:  rebac.Instance(id),
				},
				Relation: rebac.Relation(perm.ID),
				Target: rebac.Entity{
					Namespace: rebac.Global,
					Instance:  rebac.AllInstances,
				},
			})
			if err != nil {
				return err
			}
		}

		// than just store new relations
		for _, pid := range permissions {
			err := rdb.Put(rebac.Triple{
				Source: rebac.Entity{
					Namespace: Namespace,
					Instance:  rebac.Instance(id),
				},
				Relation: rebac.Relation(pid),
				Target: rebac.Entity{
					Namespace: rebac.Global,
					Instance:  rebac.AllInstances,
				},
			})
			if err != nil {
				return err
			}
		}

		return nil
	}
}
