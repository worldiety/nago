// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package token

import (
	"errors"
	"fmt"

	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/events"
)

// authorizedDescription describes the token of a client in the lists. It is a text like the one, which a user enters for
// a token of their own, and no proof of the origin.
const authorizedDescription = "Im Browser für eine Anwendung freigegeben"

func newApproveNonce(answers *answers) ApproveNonce {
	return func(subj auth.Subject, nonce Nonce, data ApprovalData) error {
		if err := mayAnswer(subj, nonce); err != nil {
			return err
		}

		if err := CheckAuthorizedUntil(data.ValidUntil); err != nil {
			return err
		}

		data.Name = ClientName(data.Name)
		if !answers.put(nonce, answer{user: subj.ID(), approved: true, data: data}) {
			return ErrNonceAnswered
		}

		return nil
	}
}

func newDenyNonce(answers *answers) DenyNonce {
	return func(subj auth.Subject, nonce Nonce) error {
		if err := mayAnswer(subj, nonce); err != nil {
			return err
		}

		if !answers.put(nonce, answer{user: subj.ID()}) {
			return ErrNonceAnswered
		}

		return nil
	}
}

// mayAnswer returns an error, if subj must not answer the request of the nonce.
func mayAnswer(subj auth.Subject, nonce Nonce) error {
	if err := auditOwnTokens(subj); err != nil {
		return err
	}

	if !nonce.Valid() {
		return ErrInvalidNonce
	}

	return nil
}

func newRedeemSecret(answers *answers, subjectFromUser user.SubjectFromUser, createUserToken CreateUserToken, bus events.Bus) RedeemSecret {
	return func(secret Secret) (_ Redemption, err error) {
		if !secret.Valid() {
			return Redemption{}, ErrInvalidSecret
		}

		// security note: an unknown secret costs a SHA-256 and a lookup, the expensive hash of a token is only
		// calculated after a user has approved the request
		ans, ok := answers.take(secret.Nonce())
		if !ok {
			return Redemption{Status: RedemptionPending}, nil
		}

		defer func() {
			if err != nil {
				// the client may try again, the user has not to
				answers.putBack(secret.Nonce(), ans)
			}
		}()

		if !ans.approved {
			return Redemption{Status: RedemptionDenied}, nil
		}

		// security note: the user of this moment and not the subject of the window, which approved: the account may
		// have been disabled or lost its permission in the meantime
		optSubj, err := subjectFromUser(user.SU(), ans.user)
		if err != nil {
			return Redemption{}, fmt.Errorf("cannot get the subject of the user: %w", err)
		}

		if optSubj.IsNone() {
			return Redemption{Status: RedemptionDenied}, nil
		}

		subj := optSubj.Unwrap()
		if auditOwnTokens(subj) != nil {
			return Redemption{Status: RedemptionDenied}, nil
		}

		id, plaintext, err := createUserToken(subj, UserCreationData{
			Name:        ans.data.Name,
			Description: authorizedDescription,
			ValidUntil:  ans.data.ValidUntil,
		})

		if errors.Is(err, ErrExpiredValidUntil) {
			// allowed until tomorrow, right before midnight
			return Redemption{Status: RedemptionDenied}, nil
		}

		if err != nil {
			return Redemption{}, fmt.Errorf("cannot create the token: %w", err)
		}

		bus.Publish(ClientAuthorized{
			ID:         id,
			User:       ans.user,
			Name:       ans.data.Name,
			ValidUntil: ans.data.ValidUntil,
		})

		return Redemption{
			Status:     RedemptionApproved,
			Token:      plaintext,
			ValidUntil: ans.data.ValidUntil,
			UserName:   subj.Name(),
			UserEmail:  subj.Email(),
		}, nil
	}
}
