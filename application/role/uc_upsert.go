// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package role

import (
	"fmt"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"strings"
	"sync"
)

func NewUpsert(mutex *sync.Mutex, repo Repository, bus events.Bus) Upsert {
	return func(subject permission.Auditable, role Role) (ID, error) {
		if err := subject.Audit(PermCreate); err != nil {
			return "", err
		}

		if err := subject.Audit(PermUpdate); err != nil {
			return "", err
		}

		mutex.Lock()
		defer mutex.Unlock()

		createNew := false
		if strings.TrimSpace(string(role.ID)) == "" {
			role.ID = data.RandIdent[ID]()
			createNew = true
		}

		optGroup, err := repo.FindByID(role.ID)
		if err != nil {
			return "", fmt.Errorf("cannot find group by id: %w", err)
		}

		if optGroup.IsSome() && createNew {
			return "", fmt.Errorf("random id collision on upsert creation")
		}

		// A managed role belongs to its module (see [Role.Managed]): Upsert neither changes it nor turns another
		// role into one, for every subject.
		if optGroup.IsSome() && optGroup.Unwrap().IsManaged() {
			return "", errManagedRoleProtected(role.ID)
		}

		role.Managed = ""

		if err := repo.Save(role); err != nil {
			return "", err
		}

		bus.Publish(Updated{Role: role.ID})

		return role.ID, nil
	}
}
