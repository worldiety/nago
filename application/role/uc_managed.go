// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package role

import (
	"fmt"
	"iter"
	"strings"
	"sync"

	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/xiter"
	"go.wdy.de/nago/pkg/xslices"
)

func NewDeclareManaged(mutex *sync.Mutex, repo Repository, bus events.Bus, rdb *rebac.DB, isSystem func(subject permission.Auditable) bool) DeclareManaged {
	return func(subject permission.Auditable, manager string, r Role) (ManagedChange, error) {
		// No permission is checked here on purpose: a declared permission would be grantable, and an operator
		// holding all permissions would get it, too. The system user is the only caller.
		if !isSystem(subject) {
			return 0, errSystemSubjectRequired
		}

		if strings.TrimSpace(manager) == "" {
			return 0, fmt.Errorf("a managed role requires the key of its module")
		}

		if strings.TrimSpace(string(r.ID)) == "" {
			return 0, fmt.Errorf("a managed role requires a stable id")
		}

		want := Role{ID: r.ID, Name: r.Name, Description: r.Description, Managed: manager}

		mutex.Lock()
		defer mutex.Unlock()

		optExisting, err := repo.FindByID(r.ID)
		if err != nil {
			return 0, fmt.Errorf("cannot find role %q: %w", r.ID, err)
		}

		if optExisting.IsNone() {
			// Triples may outlive their role, e.g. after an interrupted deletion or a role deleted by an older
			// release (see [NewDelete]). A new managed role must start empty instead of handing its id to the
			// members and permissions of a namesake, thus they are removed before the role exists.
			if err := purgeTriples(rdb, r.ID); err != nil {
				return 0, fmt.Errorf("cannot remove remaining triples of role %q: %w", r.ID, err)
			}

			if err := repo.Save(want); err != nil {
				return 0, fmt.Errorf("cannot create managed role %q: %w", r.ID, err)
			}

			bus.Publish(Updated{Role: r.ID})
			return ManagedCreated, nil
		}

		existing := optExisting.Unwrap()
		if existing.IsSystem() || (existing.IsManaged() && existing.Managed != manager) {
			return 0, errManagedRoleConflict(r.ID, existing, manager)
		}

		// The permissions go first and the flag second. If the process stops in between, the role is still an
		// ordinary one without permissions and the next declaration adopts it again. The other way round would
		// leave a managed role with permissions, which no regular use case may remove anymore.
		revoked, err := revokePermissions(rdb, r.ID)
		if err != nil {
			return 0, fmt.Errorf("cannot revoke the permissions of role %q: %w", r.ID, err)
		}

		change := ManagedAligned
		switch {
		case !existing.IsManaged():
			change = ManagedAdopted
		case existing == want && !revoked:
			return ManagedUnchanged, nil
		}

		if err := repo.Save(want); err != nil {
			return 0, fmt.Errorf("cannot save managed role %q: %w", r.ID, err)
		}

		bus.Publish(Updated{Role: r.ID})
		return change, nil
	}
}

func NewDeleteManaged(mutex *sync.Mutex, repo Repository, bus events.Bus, rdb *rebac.DB, isSystem func(subject permission.Auditable) bool) DeleteManaged {
	return func(subject permission.Auditable, manager string, id ID) error {
		if !isSystem(subject) {
			return errSystemSubjectRequired
		}

		if strings.TrimSpace(manager) == "" {
			return fmt.Errorf("a managed role requires the key of its module")
		}

		mutex.Lock()
		defer mutex.Unlock()

		optExisting, err := repo.FindByID(id)
		if err != nil {
			return fmt.Errorf("cannot find role %q: %w", id, err)
		}

		if optExisting.IsNone() {
			return nil
		}

		if existing := optExisting.Unwrap(); existing.Managed != manager {
			return errManagedRoleConflict(id, existing, manager)
		}

		// Unlike [NewDelete], the triples go first: if the process stops in between, a managed role without
		// members remains, which the module deletes again, instead of memberships without a role, which a role
		// created later under the same id would inherit.
		if err := purgeTriples(rdb, id); err != nil {
			return fmt.Errorf("cannot remove the triples of role %q: %w", id, err)
		}

		if err := repo.DeleteByID(id); err != nil {
			return fmt.Errorf("cannot delete managed role %q: %w", id, err)
		}

		bus.Publish(Deleted{Role: id})
		return nil
	}
}

func NewFindAllManaged(repo Repository, isSystem func(subject permission.Auditable) bool) FindAllManaged {
	return func(subject permission.Auditable, manager string) iter.Seq2[Role, error] {
		if !isSystem(subject) {
			return xiter.WithError[Role](errSystemSubjectRequired)
		}

		return func(yield func(Role, error) bool) {
			for r, err := range repo.All() {
				if err != nil {
					if !yield(Role{}, err) {
						return
					}

					continue
				}

				if r.Managed != manager || manager == "" {
					continue
				}

				if !yield(r, nil) {
					return
				}
			}
		}
	}
}

// purgeTriples removes every triple the role takes part in, on both sides of the relation, see [NewDelete].
func purgeTriples(rdb *rebac.DB, id ID) error {
	instance := rebac.Instance(id)
	if err := rdb.DeleteByQuery(rebac.Select().Where().Source().Is(Namespace, instance)); err != nil {
		return err
	}

	return rdb.DeleteByQuery(rebac.Select().Where().Target().Is(Namespace, instance))
}

// revokePermissions removes every permission of the role and keeps its members. A permission is any relation with
// the role as source except [rebac.Member]: a global permission as written by [NewUpdatePermissions] as well as a
// permission on a single resource. It reports whether anything has been removed.
func revokePermissions(rdb *rebac.DB, id ID) (bool, error) {
	triples, err := xslices.Collect2(rdb.Query(rebac.Select().Where().Source().Is(Namespace, rebac.Instance(id))))
	if err != nil {
		return false, err
	}

	revoked := false
	for _, triple := range triples {
		if triple.Relation == rebac.Member {
			continue
		}

		if err := rdb.Delete(triple); err != nil {
			return revoked, err
		}

		revoked = true
	}

	return revoked, nil
}
