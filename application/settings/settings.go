// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package settings keeps the configuration of an application. Global settings exist exactly once per application,
// see [GlobalSettings], [LoadGlobal] and [StoreGlobal]. The settings of a person exist once per account, see
// [UserSettings], [LoadMySettings] and [StoreMySettings]. Both are open sum types, whose members other systems
// declare as enum variants, and the zero value of each member must be valid.
//
// The Settings Management of package application shows each declared variant of [GlobalSettings] with a generated
// form in the Admin Center. The settings of a person get no generated form, an application shows them in its own
// views.
package settings

// TODO decide whether the settings of a person get generated forms, e.g. in "my account"
