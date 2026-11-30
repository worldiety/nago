// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package group

import (
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/pkg/events"

	"sync"
)

func NewDelete(mutex *sync.Mutex, bus events.Bus, repo Repository, rdb *rebac.DB) Delete {
	return func(subject permission.Auditable, id ID) error {
		if err := subject.Audit(PermDelete); err != nil {
			return err
		}

		mutex.Lock()
		defer mutex.Unlock()

		if err := repo.DeleteByID(id); err != nil {
			return err
		}

		// a deleted group must not pass on its roles or keep its members, also not to a new group with the same id
		if rdb != nil {
			if err := rdb.DeleteByQuery(rebac.Select().Where().Source().Is(Namespace, rebac.Instance(id))); err != nil {
				return err
			}

			if err := rdb.DeleteByQuery(rebac.Select().Where().Target().Is(Namespace, rebac.Instance(id))); err != nil {
				return err
			}
		}

		bus.Publish(Deleted{Group: id})

		return nil
	}
}
