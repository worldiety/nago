// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package tplmail

import (
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/presentation/core"
	"golang.org/x/text/language"
)

type MailVerificationModel struct {
	ID                user.ID
	Title             string
	Salutation        string
	Firstname         string
	Lastname          string
	Email             user.Email
	PreferredLanguage language.Tag
	ConfirmURL        core.URI
	ApplicationName   string
}

type PasswordResetModel struct {
	ID                user.ID
	Title             string
	Salutation        string
	Firstname         string
	Lastname          string
	Email             user.Email
	PreferredLanguage language.Tag
	ConfirmURL        core.URI
	ApplicationName   string
}

// OnboardingCodeModel is the model of the mail with the code, which confirms the first account of an instance.
type OnboardingCodeModel struct {
	Email           user.Email
	Code            string
	ValidMinutes    int
	ApplicationName string
}

type RegistrationLinkModel struct {
	Email           user.Email
	RegisterURL     core.URI
	ValidHours      int
	ApplicationName string
}

type AlreadyRegisteredModel struct {
	Email           user.Email
	LoginURL        core.URI
	ApplicationName string
}

// ClientAuthorizedModel is the model of [ClientAuthorized].
type ClientAuthorizedModel struct {
	ID        user.ID
	Firstname string
	Lastname  string
	Email     user.Email
	// ClientName is the one, which the client gave itself. It proves nothing.
	ClientName string
	// ValidUntil is the day, from which on the token is no longer valid, like 14.03.2027.
	ValidUntil string
	// TokensURL is the page, on which the user deletes the token.
	TokensURL       core.URI
	ApplicationName string
}
