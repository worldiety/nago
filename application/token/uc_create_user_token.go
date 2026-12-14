// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package token

import (
	"crypto/rand"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/std/concurrent"
)

// DefaultUserTokenName names a token of a user, which was created without a name.
const DefaultUserTokenName = "API-Token"

// ErrExpiredValidUntil rejects a token of a user, which would expire today or earlier.
var ErrExpiredValidUntil = std.NewLocalizedError("Ungültiges Ablaufdatum", "Ab dem gewählten Tag gilt der Token nicht mehr. Wählen Sie einen Tag nach heute oder lassen Sie das Feld leer.")

func NewCreateUserToken(mutex *sync.Mutex, repo Repository, algo user.HashAlgorithm, reverseHashLookup *concurrent.RWMap[Hash, ID]) CreateUserToken {
	return func(subj auth.Subject, cdata UserCreationData) (ID, Plaintext, error) {
		if err := auditOwnTokens(subj); err != nil {
			return "", "", err
		}

		// the token is no longer valid from that day on, see expired: a day before tomorrow gives a token, which
		// never works
		if expired(cdata.ValidUntil) {
			return "", "", ErrExpiredValidUntil
		}

		mutex.Lock()
		defer mutex.Unlock()

		// security note: see uc_create.go, the plaintext is never stored and always random
		plaintext := Plaintext(rand.Text())
		hBytes, err := plaintext.TokenHash(algo)
		if err != nil {
			return "", "", err
		}

		if _, ok := reverseHashLookup.Get(HashString(hBytes)); ok {
			return "", "", fmt.Errorf("generated hash collision from random token")
		}

		name := strings.TrimSpace(cdata.Name)
		if name == "" {
			name = DefaultUserTokenName
		}

		token := Token{
			ID:            data.RandIdent[ID](),
			Name:          name,
			Description:   strings.TrimSpace(cdata.Description),
			Algorithm:     algo,
			TokenHash:     hBytes,
			CreatedAt:     time.Now(),
			ValidUntil:    cdata.ValidUntil,
			Impersonation: option.Some(subj.ID()),
		}

		optToken, err := repo.FindByID(token.ID)
		if err != nil {
			return "", "", err
		}

		if optToken.IsSome() {
			return "", "", fmt.Errorf("token already exists")
		}

		// no rights of its own: the token authenticates as the user, see NewAuthenticateSubject
		if err := repo.Save(token); err != nil {
			return "", "", err
		}

		reverseHashLookup.Put(HashString(hBytes), token.ID)

		return token.ID, plaintext, nil
	}
}

// auditOwnTokens returns an error, if subj must not have tokens of their own, see [CreateUserToken].
//
// security note: it must be a real user, neither the anonymous subject nor a token with rights of its own, whose ID
// names the token and not a user. The subject of a token of a user is that user, so such a token can issue further
// tokens of the same user, but never gain more than the user has. The permission is an opt-in of the application: a
// token bypasses the sign-in, also a single sign-on and a second factor.
func auditOwnTokens(subj auth.Subject) error {
	if !isUser(subj) {
		return user.InvalidSubjectErr
	}

	return subj.Audit(PermCreateUserToken)
}

// isUser reports whether subj is a valid user, as opposed to the anonymous subject or a token with rights of its own.
func isUser(subj auth.Subject) bool {
	if subj == nil || !subj.Valid() || subj.ID() == "" {
		return false
	}

	_, isToken := subj.(*subject)
	return !isToken
}
