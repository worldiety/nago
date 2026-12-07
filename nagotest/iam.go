// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest

import (
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/internal/testseam"
)

// AccountMailDomain is the domain of the mail addresses of the accounts created by [IAM] and [IAMKit.AddAccounts].
const AccountMailDomain = "example.test"

// IAMKit is a lightweight nago core for tests of code, which uses the identity and access management of nago:
// roles, accounts, groups and settings with their real use cases and stores, but without an application, without
// windows and without the other systems. See [IAM].
type IAMKit struct {
	// Cfg is the configurator, which owns the systems. Further systems may be requested from it, but the kit has
	// created no application, thus nothing which requires one, e.g. a window, works.
	Cfg      *application.Configurator
	Roles    role.UseCases
	Users    user.UseCases
	Groups   group.UseCases
	Settings settings.UseCases
}

// IAM creates the role, group, settings and user management of nago within t.TempDir and creates an account for each
// given id, see [IAMKit.AddAccounts]. The stores are closed by t.Cleanup. Each call creates an independent kit, thus a
// test may create one per subtest.
func IAM(t testing.TB, accounts ...user.ID) *IAMKit {
	t.Helper()

	cfg := application.NewConfigurator()
	cfg.SetDataDir(t.TempDir())

	// registered after t.TempDir, thus the stores are closed before the directory is removed
	t.Cleanup(func() {
		if err := testseam.Release(cfg); err != nil {
			t.Errorf("nagotest: cannot release the IAM kit: %v", err)
		}
	})

	roles, err := cfg.RoleManagement()
	if err != nil {
		t.Fatalf("nagotest: cannot create the role management: %v", err)
	}

	groups, err := cfg.GroupManagement()
	if err != nil {
		t.Fatalf("nagotest: cannot create the group management: %v", err)
	}

	sets, err := cfg.SettingsManagement()
	if err != nil {
		t.Fatalf("nagotest: cannot create the settings management: %v", err)
	}

	users, err := cfg.UserManagement()
	if err != nil {
		t.Fatalf("nagotest: cannot create the user management: %v", err)
	}

	k := &IAMKit{
		Cfg:      cfg,
		Roles:    roles.UseCases,
		Users:    users.UseCases,
		Groups:   groups.UseCases,
		Settings: sets.UseCases,
	}

	k.AddAccounts(t, accounts...)

	return k
}

// AddAccounts creates an account for each given id. An account is a real nago account with exactly this id: enabled,
// with a verified mail address <id>@[AccountMailDomain] in lower case, the id with a capital initial as first name and
// no last name, and without a password, thus nobody can log in with it. Every use case treats it like any other
// account, e.g. [user.AddRoleMembers], groups or [user.Delete], which publishes [user.Deleted].
//
// Like for an account, which existed before the start, neither [user.Created] is published nor are default roles or
// groups assigned. An id or a mail address, which is already taken, fails the test.
func (k *IAMKit) AddAccounts(t testing.TB, ids ...user.ID) {
	t.Helper()

	now := time.Now()
	for _, id := range ids {
		usr := user.User{
			ID:                    id,
			Email:                 user.Email(strings.ToLower(string(id)) + "@" + AccountMailDomain),
			Contact:               user.Contact{Firstname: capitalize(string(id))},
			CreatedAt:             now,
			LastPasswordChangedAt: now,
			EMailVerified:         true,
			Status:                user.Enabled{},
		}

		if err := testseam.SaveAccount(k.Cfg, usr); err != nil {
			t.Fatalf("nagotest: cannot create account %q: %v", id, err)
		}
	}
}

func capitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}

	return string(unicode.ToUpper(r)) + s[size:]
}
