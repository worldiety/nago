// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package testseam connects the package nagotest with internals of the package application, which no application
// may reach: being internal, it can only be imported within the nago module. Package application sets the
// functions at initialization; nothing else may set them.
//
// The functions take the configurator as any, because the package application imports this package.
package testseam

import "go.wdy.de/nago/application/user"

// SaveAccount saves the account through the repository of the user management of cfg, which must be an
// *application.Configurator, and creates the user management if required. Thus, the account has the given id and
// every part of the user management sees it like an account created by [user.Create], e.g. the inverse index of mail
// addresses. Unlike [user.Create], it publishes no [user.Created] and assigns no default roles or groups, like for an
// account which existed before the start. An id or a mail address, which is already taken, is refused. It does not
// synchronize with a concurrent [user.Create].
var SaveAccount func(cfg any, usr user.User) error

// Release releases cfg, which must be an *application.Configurator: it calls the functions of
// [application.Configurator.OnDestroy], closes its stores and its signal context. If an application has been created
// from cfg, it is destroyed, unless it already is.
var Release func(cfg any) error
