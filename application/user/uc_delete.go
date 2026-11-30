// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package user

import (
	"time"

	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/pkg/events"
)

func NewDelete(eventBus events.Bus, repository Repository, rdb *rebac.DB) Delete {
	return func(subject permission.Auditable, id ID) error {
		if err := subject.Audit(PermDelete); err != nil {
			return err
		}

		optUsr, err := repository.FindByID(id)
		if err != nil {
			return err
		}

		if err := repository.DeleteByID(id); err != nil {
			return err
		}

		// a deleted account must not leave memberships, permissions or ownerships behind, also not for a new
		// account with the same id
		if rdb != nil {
			if err := rdb.DeleteByQuery(rebac.Select().Where().Source().Is(Namespace, rebac.Instance(id))); err != nil {
				return err
			}

			if err := rdb.DeleteByQuery(rebac.Select().Where().Target().Is(Namespace, rebac.Instance(id))); err != nil {
				return err
			}
		}

		// deleting is idempotent, but only an actual deletion is announced
		if optUsr.IsSome() {
			eventBus.Publish(Deleted{
				ID:        id,
				Email:     optUsr.Unwrap().Email,
				DeletedAt: time.Now(),
			})
		}

		return nil
	}
}
