// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/std"
)

const retention = 30 * 24 * time.Hour

// TestProvisionAdoptsPasswordAccount covers, that a directory takes over an existing account with a password
// without changing the way to sign in, and that deactivating locks out the password as well.
func TestProvisionAdoptsPasswordAccount(t *testing.T) {
	users := std.Must(newApp(t).UserManagement()).UseCases
	su := user.SU()

	created := std.Must(users.Create(su, user.ShortRegistrationUser{
		Firstname:        "Dora",
		Lastname:         "Alt",
		Email:            "Dora@Example.com",
		Password:         "Sup3r-Geheim!2026",
		PasswordRepeated: "Sup3r-Geheim!2026",
		Verified:         true,
	}))

	found := std.Must(users.FindProvisionable(su, "", "dora@example.com"))
	if found.IsNone() || found.Unwrap().ID != created.ID {
		t.Fatalf("the account must be found by its mail address: %v", found)
	}

	data := user.ProvisionedUser{NLSUserID: "entra-dora", Email: "dora@example.com", Firstname: "Dora", Lastname: "Neu", Active: true, DeleteAfter: retention}
	if id := std.Must(users.Provision(su, created.ID, data)); id != created.ID {
		t.Fatalf("expected the adopted account, got %s", id)
	}

	usr := std.Must(users.FindByID(su, created.ID)).Unwrap()
	if !usr.Provisioned || usr.NLSUserID != "entra-dora" || usr.Contact.Lastname != "Neu" || len(usr.PasswordHash) == 0 {
		t.Fatalf("the account has not been adopted as expected: %+v", usr)
	}

	if _, err := users.AuthenticateByPassword("dora@example.com", "Sup3r-Geheim!2026"); err != nil {
		t.Fatalf("the password must still work: %v", err)
	}

	// the directory deactivates the account
	data.Active = false
	std.Must(users.Provision(su, created.ID, data))
	usr = std.Must(users.FindByID(su, created.ID)).Unwrap()
	if usr.Enabled() || usr.DeleteAt.IsZero() || usr.DeleteAt.Before(time.Now().Add(retention-time.Minute)) {
		t.Fatalf("the account must be disabled and marked for deletion: %+v", usr)
	}

	if _, err := users.AuthenticateByPassword("dora@example.com", "Sup3r-Geheim!2026"); err == nil {
		t.Fatal("a disabled account must not sign in by password")
	}

	// a removed mark stays removed, until the directory activates and deactivates the account again
	if err := users.ScheduleDeletion(su, created.ID, time.Time{}); err != nil {
		t.Fatal(err)
	}

	std.Must(users.Provision(su, created.ID, data))
	if !std.Must(users.FindByID(su, created.ID)).Unwrap().DeleteAt.IsZero() {
		t.Fatal("a repeated deactivation must not mark the account again")
	}

	data.Active = true
	std.Must(users.Provision(su, created.ID, data))
	data.Active = false
	std.Must(users.Provision(su, created.ID, data))
	if std.Must(users.FindByID(su, created.ID)).Unwrap().DeleteAt.IsZero() {
		t.Fatal("a new deactivation must mark the account")
	}

	// an account with another identity of the identity provider is never taken over
	if _, err := users.Provision(su, created.ID, user.ProvisionedUser{NLSUserID: "entra-other", Email: "dora@example.com", Active: true}); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected a permission error, got %v", err)
	}

	if _, err := users.FindProvisionable(su, "entra-other", "dora@example.com"); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected a permission error, got %v", err)
	}
}

// TestSSOExistingOnly covers, that the single sign-on creates no accounts, if the setting says so, but still signs
// in existing ones.
func TestSSOExistingOnly(t *testing.T) {
	cfg := newApp(t)
	users := std.Must(cfg.UserManagement()).UseCases
	su := user.SU()

	std.Must(users.Provision(su, "", user.ProvisionedUser{Email: "gina@example.com", Active: true}))
	if err := std.Must(cfg.SettingsManagement()).UseCases.StoreGlobal(su, user.Settings{SSONLSServer: "https://login.example.com", SSOExistingOnly: true}); err != nil {
		t.Fatal(err)
	}

	if _, err := users.MergeSingleSignOnUser(user.SingleSignOnUser{Email: "hans@example.com"}, nil); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected a refusal, got %v", err)
	}

	if _, err := users.MergeSingleSignOnUser(user.SingleSignOnUser{Email: "gina@example.com"}, nil); err != nil {
		t.Fatalf("an existing account must sign in: %v", err)
	}
}

// TestProvisionNewAccount covers a new account without single sign-on and the deletion at the mark.
func TestProvisionNewAccount(t *testing.T) {
	users := std.Must(newApp(t).UserManagement()).UseCases
	su := user.SU()

	id := std.Must(users.Provision(su, "", user.ProvisionedUser{Email: "Emil@Example.com", Firstname: "Emil", Active: true, DeleteAfter: retention}))
	usr := std.Must(users.FindByID(su, id)).Unwrap()
	if !usr.Provisioned || usr.NLSManagedUser || !usr.RequirePasswordChange || usr.EMailVerified || usr.Email != "emil@example.com" {
		t.Fatalf("expected an invited account: %+v", usr)
	}

	if _, err := users.Provision(su, "", user.ProvisionedUser{Email: "emil@example.com", Active: true}); err == nil {
		t.Fatal("a second account with the same mail address must be refused")
	}

	if n := std.Must(users.DeleteDue(su)); n != 0 {
		t.Fatalf("no account is due, but %d have been deleted", n)
	}

	// an inactive account gets no invitation, whose asynchronous delivery could touch the account while it is
	// deleted
	id = std.Must(users.Provision(su, "", user.ProvisionedUser{Email: "ida@example.com", Active: false, DeleteAfter: retention}))
	if usr := std.Must(users.FindByID(su, id)).Unwrap(); usr.Enabled() || usr.DeleteAt.IsZero() {
		t.Fatalf("an inactive account must be disabled and marked from the start: %+v", usr)
	}

	if err := users.ScheduleDeletion(su, id, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}

	if n := std.Must(users.DeleteDue(su)); n != 1 {
		t.Fatalf("expected one deleted account, got %d", n)
	}

	if std.Must(users.FindByID(su, id)).IsSome() {
		t.Fatal("the account must be deleted")
	}

	// an account, which the directory releases, is disabled and marked
	id = std.Must(users.Provision(su, "", user.ProvisionedUser{Email: "fritz@example.com", Active: true}))
	if err := users.Unprovision(su, id, retention); err != nil {
		t.Fatal(err)
	}

	usr = std.Must(users.FindByID(su, id)).Unwrap()
	if usr.Provisioned || usr.Enabled() || usr.DeleteAt.IsZero() {
		t.Fatalf("the account must be released, disabled and marked: %+v", usr)
	}
}

// TestProvisionRefusesForeignNLSUserID covers, that an identifier of the identity provider, which belongs to another
// account, is never given to a second account.
func TestProvisionRefusesForeignNLSUserID(t *testing.T) {
	users := std.Must(newApp(t).UserManagement()).UseCases
	su := user.SU()

	std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{ID: "object-jan", Email: "jan@example.com"}, nil))
	other := std.Must(users.Provision(su, "", user.ProvisionedUser{Email: "kai@example.com", Active: true}))

	if _, err := users.Provision(su, other, user.ProvisionedUser{NLSUserID: "object-jan", Email: "kai@example.com", Active: true}); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected a permission error, got %v", err)
	}

	if _, err := users.Provision(su, "", user.ProvisionedUser{NLSUserID: "object-jan", Email: "lea@example.com", Active: true}); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected a permission error, got %v", err)
	}
}

// TestEnablingRemovesDeletionMark covers, that an administrator, who enables a disabled account, keeps it.
func TestEnablingRemovesDeletionMark(t *testing.T) {
	users := std.Must(newApp(t).UserManagement()).UseCases
	su := user.SU()

	id := std.Must(users.Provision(su, "", user.ProvisionedUser{Email: "mo@example.com", Active: false, DeleteAfter: retention}))
	if err := users.Unprovision(su, id, retention); err != nil {
		t.Fatal(err)
	}

	if err := users.UpdateAccountStatus(su, id, user.Enabled{}); err != nil {
		t.Fatal(err)
	}

	if usr := std.Must(users.FindByID(su, id)).Unwrap(); !usr.DeleteAt.IsZero() {
		t.Fatalf("the deletion mark must be removed: %+v", usr)
	}
}
