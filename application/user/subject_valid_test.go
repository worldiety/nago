// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package user

import (
	"context"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/pkg/blob/mem"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/pkg/events"
)

// A view, which is held for long, e.g. by the lookup of the access tokens, is valid only as long as its user is
// enabled and exists: Valid reloads the user after a change or a deletion. Counter row: an enabled user is valid.
func TestViewOfValidFollowsUser(t *testing.T) {
	users := data.NewNotifyRepository(nil, Repository(json.NewSloppyJSONRepository[User, ID](mem.NewBlobStore("users"))))
	rdb := option.Must(rebac.NewDB(mem.NewBlobStore("rebac")))
	viewOf := NewViewOf(func() context.Context { return context.Background() }, events.NewEventBus(), users, rdb)

	usr := User{ID: "alice", EMailVerified: true, Status: Enabled{}}
	if err := users.Save(usr); err != nil {
		t.Fatal(err)
	}

	view := option.Must(viewOf(SU(), usr.ID)).Unwrap()
	if !view.Valid() {
		t.Fatal("counter row: an enabled user is valid")
	}

	usr.Status = Disabled{}
	if err := users.Save(usr); err != nil {
		t.Fatal(err)
	}

	if view.Valid() {
		t.Error("a disabled user must not stay valid")
	}

	usr.Status = Enabled{}
	if err := users.Save(usr); err != nil {
		t.Fatal(err)
	}

	if !view.Valid() {
		t.Error("an enabled user must be valid again")
	}

	if err := users.DeleteByID(usr.ID); err != nil {
		t.Fatal(err)
	}

	if view.Valid() {
		t.Error("a deleted user must not stay valid")
	}
}
