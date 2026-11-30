// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package user

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/std"
)

func NewFindProvisionable(repo Repository, idx *UserIndex) FindProvisionable {
	return func(subject permission.Auditable, nlsID NLSUserID, email Email) (option.Opt[User], error) {
		if err := subject.Audit(PermProvision); err != nil {
			return option.None[User](), err
		}

		optUsr, err := findSingleSignOnUser(repo, idx, SingleSignOnUser{ID: nlsID, Email: NormalizeEmail(email)})
		if err != nil {
			return option.None[User](), err
		}

		if optUsr.IsNone() {
			return option.None[User](), nil
		}

		return option.Some(optUsr.Unwrap()), nil
	}
}

func NewProvision(mutex *sync.Mutex, bus events.Bus, repo Repository, idx *UserIndex, loadGlobal settings.LoadGlobal, rdb *rebac.DB) Provision {
	return func(subject permission.Auditable, id ID, pu ProvisionedUser) (ID, error) {
		if err := subject.Audit(PermProvision); err != nil {
			return "", err
		}

		mutex.Lock()
		defer mutex.Unlock()

		pu.Email = NormalizeEmail(pu.Email)
		if !pu.Email.Valid() {
			return "", std.NewLocalizedError("Ungültige E-Mail-Adresse", "Die angegebene E-Mail-Adresse ist nicht gültig.").WithError(InvalidEMailErr)
		}

		if id == "" {
			return provisionNew(bus, repo, idx, loadGlobal, rdb, pu)
		}

		optUsr, err := repo.FindByID(id)
		if err != nil {
			return "", fmt.Errorf("cannot find user by id: %w", err)
		}

		if optUsr.IsNone() {
			return "", fmt.Errorf("user %s: %w", id, os.ErrNotExist)
		}

		usr := optUsr.Unwrap()

		// security note: the same rule as for the single sign-on, see findSingleSignOnUser
		if pu.NLSUserID != "" && usr.NLSUserID != "" && usr.NLSUserID != pu.NLSUserID {
			return "", fmt.Errorf("user %s belongs to the external identity %s, but %s was provided: %w", usr.ID, usr.NLSUserID, pu.NLSUserID, os.ErrPermission)
		}

		if err := checkNLSUserIDFree(idx, pu.NLSUserID, usr.ID); err != nil {
			return "", err
		}

		// the directory has verified the new address, like the identity provider of the single sign-on
		if !usr.Email.Equals(pu.Email) {
			usr, err = applyEmailChange(bus, repo, idx, usr, pu.Email, emailChangeOptions{KeepVerified: true})
			if err != nil {
				return "", err
			}
		}

		wasProvisioned := usr.Provisioned
		wasEnabled := usr.Enabled()
		if pu.NLSUserID != "" {
			usr.NLSUserID = pu.NLSUserID
		}

		applyProvisionedContact(&usr, pu)
		usr.Provisioned = true
		applyProvisionedStatus(&usr, pu, wasEnabled && wasProvisioned, !wasProvisioned)

		if err := repo.Save(usr); err != nil {
			return "", fmt.Errorf("cannot save user: %w", err)
		}

		return usr.ID, nil
	}
}

func provisionNew(bus events.Bus, repo Repository, idx *UserIndex, loadGlobal settings.LoadGlobal, rdb *rebac.DB, pu ProvisionedUser) (ID, error) {
	if _, used, err := idx.LookupMail(pu.Email); err != nil {
		return "", fmt.Errorf("cannot lookup mail: %w", err)
	} else if used {
		return "", std.NewLocalizedError("Konto nicht angelegt", "Die E-Mail-Adresse wird bereits verwendet.").WithError(EMailAlreadyInUseErr)
	}

	if err := checkNLSUserIDFree(idx, pu.NLSUserID, ""); err != nil {
		return "", err
	}

	cfg := settings.ReadGlobal[Settings](loadGlobal)
	now := time.Now()
	usr := User{
		ID:          data.RandIdent[ID](),
		Email:       pu.Email,
		NLSUserID:   pu.NLSUserID,
		CreatedAt:   now,
		Provisioned: true,
		Status:      Enabled{},
	}

	applyProvisionedContact(&usr, pu)

	notify := false
	if cfg.HasSSO() {
		usr.NLSManagedUser = true
		usr.EMailVerified = true
	} else {
		// like an account, which an admin creates without a password: the person confirms the address and sets a
		// password by the verification mail
		salt, hash, err := data.RandIdent[Password]().Hash(Argon2IdMin)
		if err != nil {
			return "", err
		}

		usr.Algorithm = Argon2IdMin
		usr.Salt = salt
		usr.PasswordHash = hash
		usr.LastPasswordChangedAt = now
		usr.RequirePasswordChange = true
		usr.VerificationCode = NewCode(DefaultVerificationLifeTime)
		notify = pu.Active
	}

	applyProvisionedStatus(&usr, pu, true, true)

	if optUsr, err := repo.FindByID(usr.ID); err != nil || optUsr.IsSome() {
		if err != nil {
			return "", fmt.Errorf("cannot find user by id: %w", err)
		}

		return "", fmt.Errorf("random id collision: %s: %w", usr.ID, os.ErrExist)
	}

	if err := repo.Save(usr); err != nil {
		return "", fmt.Errorf("cannot save user: %w", err)
	}

	// the account exists before the first sign-in, thus the defaults of the single sign-on are applied here
	for _, rid := range cfg.DefaultSSORoles {
		if err := rdb.Put(membership(role.Namespace, rebac.Instance(rid), Namespace, rebac.Instance(usr.ID))); err != nil {
			return "", err
		}
	}

	for _, gid := range cfg.DefaultSSOGroups {
		if err := rdb.Put(membership(group.Namespace, rebac.Instance(gid), Namespace, rebac.Instance(usr.ID))); err != nil {
			return "", err
		}
	}

	PublishUserCreated(bus, usr, notify)

	return usr.ID, nil
}

// checkNLSUserIDFree refuses an identifier of the identity provider, which belongs to another account, because the
// single sign-on would sign in the wrong account by it.
func checkNLSUserIDFree(idx *UserIndex, nlsID NLSUserID, owner ID) error {
	if nlsID == "" {
		return nil
	}

	other, ok, err := idx.LookupNLSUserID(nlsID)
	if err != nil {
		return fmt.Errorf("cannot lookup nls user id: %w", err)
	}

	if ok && other != owner {
		return fmt.Errorf("the external identity %s belongs to the account %s: %w", nlsID, other, os.ErrPermission)
	}

	return nil
}

func applyProvisionedContact(usr *User, pu ProvisionedUser) {
	usr.Contact.Firstname = pu.Firstname
	usr.Contact.Lastname = pu.Lastname
	usr.Contact.Position = pu.Position
	usr.Contact.CompanyName = pu.CompanyName
	usr.Contact.Phone = pu.Phone
	usr.Contact.MobilePhone = pu.MobilePhone
	if pu.PreferredLanguage != "" {
		usr.Contact.DisplayLanguage = pu.PreferredLanguage
	}
}

// applyProvisionedStatus enables or disables the account. A deactivation marks the account for deletion, if it is
// a change from active to inactive or if the account becomes provisioned just now.
func applyProvisionedStatus(usr *User, pu ProvisionedUser, wasActive bool, becomesProvisioned bool) {
	if pu.Active {
		usr.Status = Enabled{}
		usr.DeleteAt = time.Time{}
		return
	}

	usr.Status = Disabled{}
	if (wasActive || becomesProvisioned) && usr.DeleteAt.IsZero() {
		usr.DeleteAt = time.Now().Add(pu.DeleteAfter)
	}
}

func NewUnprovision(mutex *sync.Mutex, repo Repository) Unprovision {
	return func(subject permission.Auditable, id ID, deleteAfter time.Duration) error {
		if err := subject.Audit(PermProvision); err != nil {
			return err
		}

		mutex.Lock()
		defer mutex.Unlock()

		optUsr, err := repo.FindByID(id)
		if err != nil {
			return fmt.Errorf("cannot find user by id: %w", err)
		}

		if optUsr.IsNone() {
			return nil
		}

		usr := optUsr.Unwrap()
		usr.Provisioned = false
		usr.Status = Disabled{}
		if usr.DeleteAt.IsZero() {
			usr.DeleteAt = time.Now().Add(deleteAfter)
		}

		return repo.Save(usr)
	}
}

func NewScheduleDeletion(mutex *sync.Mutex, repo Repository) ScheduleDeletion {
	return func(subject permission.Auditable, id ID, at time.Time) error {
		if err := subject.Audit(PermDelete); err != nil {
			return err
		}

		mutex.Lock()
		defer mutex.Unlock()

		optUsr, err := repo.FindByID(id)
		if err != nil {
			return fmt.Errorf("cannot find user by id: %w", err)
		}

		if optUsr.IsNone() {
			return fmt.Errorf("user %s: %w", id, os.ErrNotExist)
		}

		usr := optUsr.Unwrap()
		usr.DeleteAt = at
		return repo.Save(usr)
	}
}

func NewDeleteDue(mutex *sync.Mutex, repo Repository, deleteFn Delete) DeleteDue {
	return func(subject permission.Auditable) (int, error) {
		if err := subject.Audit(PermDelete); err != nil {
			return 0, err
		}

		var due []ID
		for usr, err := range repo.All() {
			if err != nil {
				return 0, err
			}

			if isDue(usr, time.Now()) {
				due = append(due, usr.ID)
			}
		}

		var errs []error
		n := 0
		for _, id := range due {
			deleted, err := deleteIfDue(mutex, repo, subject, deleteFn, id)
			if err != nil {
				slog.Error("cannot delete an account at its deletion mark", "user", id, "err", err)
				errs = append(errs, fmt.Errorf("user %s: %w", id, err))
				continue
			}

			if deleted {
				n++
			}
		}

		return n, errors.Join(errs...)
	}
}

// deleteIfDue deletes the account, if it is still due: the directory or an administrator may have activated it or
// removed its mark since it has been found.
func deleteIfDue(mutex *sync.Mutex, repo Repository, subject permission.Auditable, deleteFn Delete, id ID) (bool, error) {
	mutex.Lock()
	defer mutex.Unlock()

	optUsr, err := repo.FindByID(id)
	if err != nil {
		return false, err
	}

	if optUsr.IsNone() || !isDue(optUsr.Unwrap(), time.Now()) {
		return false, nil
	}

	return true, deleteFn(subject, id)
}

func isDue(usr User, now time.Time) bool {
	return !usr.DeleteAt.IsZero() && !usr.DeleteAt.After(now)
}
