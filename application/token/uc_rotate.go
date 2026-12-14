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
	"os"
	"sync"

	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/std/concurrent"
)

func NewRotate(mutex *sync.Mutex, repo Repository, algo user.HashAlgorithm, reverseHashLookup *concurrent.RWMap[Hash, ID], subjectLookup *concurrent.RWMap[Plaintext, authenticated]) Rotate {
	return func(subject auth.Subject, id ID) (Plaintext, error) {
		mutex.Lock()
		defer mutex.Unlock()

		if !subject.Valid() {
			return "", user.InvalidSubjectErr
		}

		optToken, err := repo.FindByID(id)
		if err != nil {
			return "", err
		}

		if optToken.IsNone() {
			return "", os.ErrNotExist
		}

		token := optToken.Unwrap()
		if !rotationAllowed(subject, rebac.Namespace(repo.Name()), token) {
			return "", user.PermissionDeniedErr
		}

		oldHash := HashString(token.TokenHash)

		plaintext := Plaintext(rand.Text())
		hBytes, err := plaintext.TokenHash(algo)
		if err != nil {
			return "", err
		}

		// security note: see uc_create.go
		hash := HashString(hBytes)

		if _, ok := reverseHashLookup.Get(hash); ok {
			return "", fmt.Errorf("generated hash collision from random token")
		}

		token.TokenHash = hBytes
		token.Algorithm = algo

		if err := repo.Save(token); err != nil {
			return "", err
		}

		// security note: delete is important to immediately disable any future token requests using the old token,
		// also those, which already authenticated with it and are served from the in-memory lookup of the subjects
		reverseHashLookup.Delete(oldHash)
		reverseHashLookup.Put(hash, token.ID)
		subjectLookup.DeleteFunc(func(_ Plaintext, a authenticated) bool {
			return a.token == token.ID
		})

		return plaintext, nil
	}
}

// rotationAllowed reports whether subject may rotate the token. A token, which acts as a user, only that user
// rotates: the rotation hands out the new plaintext, which would let anyone else act as that user. Others,
// administrators too, may only delete it. The user needs PermCreateUserToken, because a new plaintext is as good as
// a new token. Any other token is rotated with PermRotate on it.
func rotationAllowed(subject auth.Subject, ns rebac.Namespace, token Token) bool {
	if token.Impersonation.IsSome() {
		uid := token.Impersonation.Unwrap()
		return uid != "" && uid == subject.ID() && subject.HasPermission(PermCreateUserToken)
	}

	return subject.HasResourcePermission(ns, rebac.Instance(token.ID), PermRotate)
}
