// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package scim lets an external directory like Microsoft Entra ID or Okta provision the accounts and groups of a
// nago instance by SCIM 2.0 (RFC 7643 and RFC 7644). The directory pushes its changes, nago only answers. Signing
// in stays with the login service: SCIM only makes sure, that the accounts exist before, stay up to date, are
// disabled, as soon as the directory revokes the access, and are deleted after a period, see [Settings].
//
// The protocol itself is implemented by package go.wdy.de/nago/pkg/scim, this package maps it to accounts
// ([user.Provision]) and groups ([group.Group.Provisioned]).
//
// Security note: the token of the directory is trusted like the directory itself. It takes over existing accounts
// by their mail address, like the single sign-on does, and may change their address afterward. Whoever holds the
// token can therefore take over any account, which does not belong to another identity of the identity provider,
// including local administrators. This is an accepted risk: the token must be kept like an administrator password.
package scim

import (
	"encoding/json"
	"time"

	"github.com/worldiety/enum"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/data"
)

// DefaultDeletionDays is the default period after a deactivation, after which an account is deleted.
const DefaultDeletionDays = 30

var PermProvision = permission.Declare[CreateUser]("nago.scim.provision", "Verzeichnisabgleich per SCIM", "Träger dieser Berechtigung, in der Regel das Token eines Verzeichnisdienstes wie Microsoft Entra ID, können Konten und Gruppen über die SCIM-Schnittstelle anlegen, ändern und entfernen.")

// Settings of the SCIM provisioning, which an administrator edits on the SCIM page.
type Settings struct {
	// ExternalIDIsObjectID takes the externalId of a user as the identifier of the identity provider, see
	// [user.User.NLSUserID]. In Microsoft Entra ID, the mapping of externalId must be changed from mailNickname to
	// objectId for that. The single sign-on then finds a provisioned account by it, even if the mail address
	// differs.
	ExternalIDIsObjectID bool `json:"externalIdIsObjectId,omitempty" label:"Externe ID ist die Entra-Objekt-ID" supportingText:"Nur einschalten, wenn in Entra das Mapping für externalId auf objectId steht. Dann findet der SSO-Login ein bereitgestelltes Konto über die Objekt-ID, auch wenn die E-Mail-Adresse abweicht."`

	// DeletionDays is the period after a deactivation by the directory, after which the account is deleted. Zero
	// means [DefaultDeletionDays].
	DeletionDays int `json:"deletionDays,omitempty" label:"Löschfrist in Tagen" supportingText:"So lange nach der Deaktivierung durch den Verzeichnisdienst bleibt ein Konto gesperrt erhalten, danach wird es gelöscht. Leer oder 0 bedeutet 30 Tage."`
}

func (s Settings) GlobalSettings() bool { return true }

var _ = enum.Variant[settings.GlobalSettings, Settings](
	enum.Rename[Settings]("nago.scim.settings"),
)

// DeletionPeriod returns the period, after which a deactivated account is deleted.
func (s Settings) DeletionPeriod() time.Duration {
	days := s.DeletionDays
	if days <= 0 {
		days = DefaultDeletionDays
	}

	return time.Duration(days) * 24 * time.Hour
}

// UserRecord links an account to its SCIM resource. It keeps the resource exactly as the directory has sent it,
// because the directory compares what it reads with its own values and sends a change for every difference.
type UserRecord struct {
	ID           user.ID         `json:"id"`
	UserName     string          `json:"userName"`
	ExternalID   string          `json:"externalId,omitempty"`
	Resource     json.RawMessage `json:"resource"`
	Created      time.Time       `json:"created"`
	LastModified time.Time       `json:"lastModified"`
}

func (r UserRecord) Identity() user.ID {
	return r.ID
}

func (r UserRecord) WithIdentity(id user.ID) UserRecord {
	r.ID = id
	return r
}

// GroupRecord links a group to its SCIM resource. The members are not part of the resource, they live in the ReBAC
// system like the members of every other group.
type GroupRecord struct {
	ID           group.ID        `json:"id"`
	DisplayName  string          `json:"displayName"`
	ExternalID   string          `json:"externalId,omitempty"`
	Resource     json.RawMessage `json:"resource"`
	Created      time.Time       `json:"created"`
	LastModified time.Time       `json:"lastModified"`
}

func (r GroupRecord) Identity() group.ID {
	return r.ID
}

func (r GroupRecord) WithIdentity(id group.ID) GroupRecord {
	r.ID = id
	return r
}

type UserRepository data.Repository[UserRecord, user.ID]
type GroupRepository data.Repository[GroupRecord, group.ID]
