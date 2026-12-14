// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package token

import (
	"context"
	"fmt"
	"iter"
	"sync"
	"time"

	"github.com/worldiety/i18n"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/std/concurrent"
	"go.wdy.de/nago/pkg/xtime"
	"golang.org/x/text/language"
)

const Namespace rebac.Namespace = "nago.iam.token"

var (
	StrResName = i18n.MustString("nago.token.resources.name", i18n.Values{language.German: "Token", language.English: "Token"})
	StrResDesc = i18n.MustString("nago.token.resources.desc", i18n.Values{language.German: "Token und assoziierte Berechtigungen.", language.English: "Token and associated permissions."})
)

type CreationData struct {
	Name        string
	Description string          `label:"Beschreibung"`
	Plaintext   Plaintext       `label:"Token" supportingText:"Optional vorgegebener Token, leer lassen, um einen neuen sicheren Zufallstoken zu generieren."`
	ValidUntil  xtime.Date      `label:"Gültig bis"`
	Groups      []group.ID      `label:"Gruppen" source:"nago.groups"`
	Roles       []role.ID       `label:"Rollen" source:"nago.roles"`
	Permissions []permission.ID `label:"Berechtigungen" source:"nago.permissions"`
	Resources   map[user.Resource][]permission.ID
}

// Create allocates a new token and returns the generated Hash and Plaintext. The Plaintext is never stored.
type Create func(subject auth.Subject, data CreationData) (ID, Plaintext, error)

// UserCreationData describes a token of its own, which a user creates for themselves, see [CreateUserToken].
type UserCreationData struct {
	Name        string     `label:"Name" supportingText:"Wofür der Token gedacht ist, z. B. ein Skript oder ein Werkzeug."`
	Description string     `label:"Beschreibung"`
	ValidUntil  xtime.Date `label:"Läuft ab am" supportingText:"Optional, ab diesem Tag gilt der Token nicht mehr. Leer lassen für unbefristet."`
}

// CreateUserToken creates a token of the subject itself, which authenticates as the subject: it has no rights of
// its own, but inherits and follows the current permissions of the user, also when roles or groups change later. It
// requires [PermCreateUserToken], because such a token bypasses the sign-in, also a single sign-on and a second
// factor; the token cannot do anything else the user cannot do. The plaintext is returned once and never stored.
type CreateUserToken func(subject auth.Subject, data UserCreationData) (ID, Plaintext, error)

// FindUserTokens lists the tokens of the subject itself, see [CreateUserToken]. Unlike [FindAll], it never contains
// the tokens of others, also not for an administrator. It requires [PermCreateUserToken].
type FindUserTokens func(subject auth.Subject) iter.Seq2[Token, error]

// AuthenticateSubject returns always a [auth.Subject]. If the plaintext token is unknown or out of life, an invalid
// subject is returned. The same applies to a token of a user (see [CreateUserToken]), as long as the user lacks
// [PermCreateUserToken]. Errors are only returned, if the infrastructure fails.
type AuthenticateSubject func(plaintext Plaintext) (auth.Subject, error)

// Delete removes a token. A subject can always remove his tokens.
type Delete func(subject auth.Subject, id ID) error

// Rotate keeps all settings of the given token but assigns a new token. A token, which acts as a user (see
// [CreateUserToken]), only that user rotates, because the new plaintext would let anyone else act as the user. The
// user needs [PermCreateUserToken] for it like for a new token.
type Rotate func(subject auth.Subject, id ID) (Plaintext, error)

// FindAll returns all those tokens, which are in the visible scope. At least, a valid user can always see his own
// tokens.
type FindAll func(subject auth.Subject) iter.Seq2[Token, error]

type FindByID func(subject auth.Subject, id ID) (option.Opt[Token], error)

// deprecated: use rebac api
type ResolvedTokenRights struct {
	Impersonated bool
	Groups       []group.Group
	Roles        []role.Role
	Permissions  []permission.Permission
}

// deprecated: use rebac api
type ResolveTokenRights func(subject auth.Subject, id ID) (ResolvedTokenRights, error)

type Repository data.Repository[Token, ID]
type UseCases struct {
	Create              Create
	CreateUserToken     CreateUserToken
	FindUserTokens      FindUserTokens
	ApproveNonce        ApproveNonce
	DenyNonce           DenyNonce
	RedeemSecret        RedeemSecret
	Delete              Delete
	AuthenticateSubject AuthenticateSubject
	FindAll             FindAll
	Rotate              Rotate
	ResolveTokenRights  ResolveTokenRights
	FindByID            FindByID
	Resources           rebac.Resources
}

func NewUseCases(
	ctx context.Context,
	repository Repository,
	subjectFromUser user.SubjectFromUser,
	findGroupByID group.FindByID,
	findRoleByID role.FindByID,
	findUserByID user.FindByID,
	getAnonUser user.GetAnonUser,
	rdb *rebac.DB,
	bus events.Bus,
) (UseCases, error) {
	var mutex sync.Mutex

	// the reverse lookup keeps all plaintext tokens in memory and makes an O(1) lookup for the token so that
	// a potential REST api can be as fast as possible and only the initial call is slow
	subjectLookup := &concurrent.RWMap[Plaintext, authenticated]{}

	reverseHashLookup := &concurrent.RWMap[Hash, ID]{}

	// security note: we must ensure, that at no time we have a collision for the token.
	// let us initially build the reverse hash lookup table
	init := func() error {
		mutex.Lock()
		defer mutex.Unlock()

		for token, err := range repository.All() {
			if err != nil {
				return err
			}

			h := HashString(token.TokenHash)

			if id, ok := reverseHashLookup.Get(h); ok {
				return fmt.Errorf("ambigous api access token: %s is shared by %s and %s", h, id, token.ID)
			}

			reverseHashLookup.Put(h, token.ID)
		}

		return nil
	}

	if err := init(); err != nil {
		return UseCases{}, err
	}

	repo := data.NewNotifyRepository(nil, repository)

	repo.AddDeletedObserver(func(repository data.Repository[Token, ID], deleted data.Deleted[ID]) error {
		// note, that these clean up functions are all O(n), but at least it is in memory and probably
		// fast enough for anything a nago app will ever serve.
		// by the token and not by the subject: the subject of an impersonating token is the user
		subjectLookup.DeleteFunc(func(t Plaintext, a authenticated) bool {
			return a.token == deleted.ID
		})

		reverseHashLookup.DeleteFunc(func(hash Hash, id ID) bool {
			return id == deleted.ID
		})

		return nil
	})

	const algo = user.Argon2IdMin

	createUserToken := NewCreateUserToken(&mutex, repo, algo, reverseHashLookup)
	answers := newAnswers(time.Now)

	return UseCases{
		Delete:              NewDelete(&mutex, repo),
		FindAll:             NewFindAll(repo),
		Create:              NewCreate(&mutex, repo, algo, reverseHashLookup, rdb),
		CreateUserToken:     createUserToken,
		FindUserTokens:      NewFindUserTokens(repo),
		ApproveNonce:        newApproveNonce(answers),
		DenyNonce:           newDenyNonce(answers),
		RedeemSecret:        newRedeemSecret(answers, subjectFromUser, createUserToken, bus),
		AuthenticateSubject: NewAuthenticateSubject(ctx, &mutex, repo, algo, reverseHashLookup, subjectFromUser, subjectLookup, getAnonUser, findRoleByID, rdb),
		Rotate:              NewRotate(&mutex, repo, algo, reverseHashLookup, subjectLookup),
		FindByID:            NewFindByID(repo),
		ResolveTokenRights: NewResolveTokenRights(
			repo,
			findGroupByID,
			findRoleByID,
			findUserByID,
		),
		Resources: rebac.NewRepositoryResources(StrResName, StrResDesc, repo),
	}, nil
}
