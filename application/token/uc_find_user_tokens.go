// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package token

import (
	"iter"

	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
)

func NewFindUserTokens(repo Repository) FindUserTokens {
	return func(subj auth.Subject) iter.Seq2[Token, error] {
		return func(yield func(Token, error) bool) {
			if !isUser(subj) {
				yield(Token{}, user.InvalidSubjectErr)
				return
			}

			for token, err := range repo.All() {
				if err != nil {
					if !yield(Token{}, err) {
						return
					}

					continue
				}

				if token.Impersonation.UnwrapOr("") != subj.ID() {
					continue
				}

				if !yield(token, nil) {
					return
				}
			}
		}
	}
}
