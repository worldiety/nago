// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package user

import (
	"context"
	"fmt"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/std/concurrent"
)

func NewViewOf(ctx func() context.Context, bus events.Bus, users data.NotifyRepository[User, ID], rdb *rebac.DB) SubjectFromUser {
	var cachedViews concurrent.RWMap[ID, *viewImpl]

	users.AddDeletedObserver(func(repository data.Repository[User, ID], deleted data.Deleted[ID]) error {
		// a view, which is still held, e.g. by the lookup of the access tokens, reloads and finds the user gone
		if v, ok := cachedViews.Get(deleted.ID); ok {
			v.invalidate()
		}

		cachedViews.Delete(deleted.ID)
		return nil
	})

	users.AddSavedObserver(func(repository data.Repository[User, ID], saved data.Saved[User, ID]) error {
		if v, ok := cachedViews.Get(saved.ID); ok {
			v.invalidate()
		}

		return nil
	})

	events.SubscribeFor[role.Updated](bus, func(evt role.Updated) {
		// cannot decide efficiently which users are affected, thus clear it
		cachedViews.Clear()
	})

	events.SubscribeFor[role.Deleted](bus, func(evt role.Deleted) {
		// cannot decide efficiently which users are affected, thus clear it
		cachedViews.Clear()
	})

	events.SubscribeFor[group.Updated](bus, func(evt group.Updated) {
		// cannot decide efficiently which users are affected, thus clear it
		cachedViews.Clear()
	})

	events.SubscribeFor[group.Deleted](bus, func(evt group.Deleted) {
		// cannot decide efficiently which users are affected, thus clear it
		cachedViews.Clear()
	})

	return func(_ permission.Auditable, id ID) (option.Opt[Subject], error) {
		// TODO not sure what permissions we need, this is only system anyway

		if usr, ok := cachedViews.Get(id); ok {
			return option.Some[Subject](usr), nil
		}

		optUsr, err := users.FindByID(id)
		if err != nil {
			return option.None[Subject](), fmt.Errorf("failed to find user by id: %w", err)
		}

		if optUsr.IsNone() {
			return option.None[Subject](), nil
		}

		usr := newViewImpl(ctx, rdb, users, optUsr.Unwrap())
		cachedViews.Put(id, usr)

		return option.Some[Subject](usr), nil
	}
}
