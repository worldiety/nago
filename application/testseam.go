// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"fmt"
	"os"
	"strings"

	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/internal/testseam"
)

// The seam is reachable through the internal package testseam only, thus from nagotest, but neither from an
// application nor from a person or a token.
func init() {
	testseam.SaveAccount = func(cfg any, usr user.User) error {
		return cfg.(*Configurator).saveAccount(usr)
	}

	testseam.Release = func(cfg any) error {
		return cfg.(*Configurator).release()
	}
}

// saveAccount implements [testseam.SaveAccount].
func (c *Configurator) saveAccount(usr user.User) error {
	users, err := c.UserManagement()
	if err != nil {
		return fmt.Errorf("cannot get user management: %w", err)
	}

	if strings.TrimSpace(string(usr.ID)) == "" {
		return fmt.Errorf("an account requires an id")
	}

	usr.Email = user.NormalizeEmail(usr.Email)
	if !usr.Email.Valid() {
		return fmt.Errorf("account %q: invalid mail address %q", usr.ID, usr.Email)
	}

	optUsr, err := c.userManagement.repository.FindByID(usr.ID)
	if err != nil {
		return fmt.Errorf("cannot find account %q: %w", usr.ID, err)
	}

	if optUsr.IsSome() {
		return fmt.Errorf("account %q: id already taken: %w", usr.ID, os.ErrExist)
	}

	used, err := users.UseCases.EMailUsed(usr.Email)
	if err != nil {
		return fmt.Errorf("cannot check mail address %q: %w", usr.Email, err)
	}

	if used {
		return fmt.Errorf("account %q: mail address %q already taken: %w", usr.ID, usr.Email, os.ErrExist)
	}

	// the notifying repository of the user management, so that its index sees the account
	return c.userManagement.repository.Save(usr)
}

// release implements [testseam.Release]. Each step does nothing, if the application has already done the same.
func (c *Configurator) release() error {
	if app := c.app.Load(); app != nil {
		app.Destroy()
	}

	c.done()
	c.callDestructors()

	if c.stores == nil {
		return nil
	}

	return c.stores.Close()
}
