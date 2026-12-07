// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package role

import (
	"errors"

	"go.wdy.de/nago/pkg/std"
)

// ErrManagedRole is the cause of every refusal to change a managed role through a regular use case, see
// [Role.Managed]. Use errors.Is to detect it.
var ErrManagedRole = errors.New("the role is managed by a module")

// ErrManagedRoleConflict is the cause, if [DeclareManaged] or [DeleteManaged] meets a role, which the calling
// module does not manage: a system role or a role of another module for both, and additionally an ordinary role for
// [DeleteManaged]. Use errors.Is to detect it.
var ErrManagedRoleConflict = errors.New("the role id belongs to a role, which the module does not manage")

// errSystemRoleProtected is returned when a caller tries to delete a system role or to replace its
// permissions. It is a business rule, not a permission problem: not even a super user may do it, because the
// permission set belongs to the feature that declared the role and is restored on the next start anyway.
func errSystemRoleProtected(id ID) error {
	return std.NewLocalizedError(
		"Systemrolle",
		"Die Rolle "+string(id)+" wird von der Anwendung verwaltet. Sie kann weder gelöscht noch in ihren Berechtigungen verändert werden. Mitglieder können weiterhin zugewiesen werden.",
	)
}

// errManagedRoleProtected is returned when a regular use case is asked to change a managed role. Like
// [errSystemRoleProtected] it is a business rule and refused for every subject, the system user included: only the
// managing module changes the role, through [DeclareManaged] and [DeleteManaged].
func errManagedRoleProtected(id ID) error {
	return std.NewLocalizedError(
		"Verwaltete Rolle",
		"Die Rolle "+string(id)+" wird von der Anwendung verwaltet. Name, Beschreibung und Berechtigungen lassen sich nicht ändern, und die Rolle lässt sich nicht löschen. Mitglieder können weiterhin zugewiesen werden.",
	).WithError(ErrManagedRole)
}

// errManagedRoleConflict is returned when the id of a managed role is taken by a role, which the module does not
// manage. The message names the id, so that the operator can find the role in question.
func errManagedRoleConflict(id ID, existing Role, manager string) error {
	var desc string
	switch {
	case existing.IsSystem():
		desc = "Die Kennung " + string(id) + " gehört einer Systemrolle. Sie kann nicht als verwaltete Rolle von " + manager + " geführt werden."
	case existing.IsManaged():
		desc = "Die Kennung " + string(id) + " gehört einer Rolle, die " + existing.Managed + " verwaltet. Sie kann nicht als verwaltete Rolle von " + manager + " geführt werden."
	default:
		desc = "Die Rolle " + string(id) + " wird nicht von " + manager + " verwaltet."
	}

	return std.NewLocalizedError("Kennung belegt", desc).WithError(ErrManagedRoleConflict)
}

// errSystemSubjectRequired is returned when anybody but the system user calls a use case for managed roles. nago
// declares no permission for these use cases, thus no user and no token can hold one.
var errSystemSubjectRequired = std.NewLocalizedError(
	"Keine Berechtigung",
	"Verwaltete Rollen ändert nur die Anwendung selbst.",
)
