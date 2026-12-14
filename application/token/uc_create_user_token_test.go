// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package token

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/blob/mem"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/pkg/std/concurrent"
	"go.wdy.de/nago/pkg/xtime"
)

// userSubject is a signed-in user, who may create tokens of their own, if createOwn, and has no other permission,
// unless admin: then it has every permission, also on every resource, like an administrator.
type userSubject struct {
	user.Subject // not implemented, panics
	id           user.ID
	createOwn    bool
	admin        bool
}

func (s userSubject) ID() user.ID   { return s.id }
func (s userSubject) Valid() bool   { return true }
func (s userSubject) Name() string  { return "name of " + string(s.id) }
func (s userSubject) Email() string { return string(s.id) + "@example.com" }
func (s userSubject) HasPermission(p permission.ID) bool {
	return s.admin || s.createOwn && p == PermCreateUserToken
}
func (s userSubject) Audit(p permission.ID) error {
	if s.HasPermission(p) {
		return nil
	}
	return user.PermissionDeniedError(p)
}
func (s userSubject) HasResourcePermission(rebac.Namespace, rebac.Instance, permission.ID) bool {
	return s.admin
}

// livePermission is a user, whose permission for tokens of their own changes while the subject is in use.
type livePermission struct {
	userSubject
	mayOwn *bool
}

func (s livePermission) HasPermission(p permission.ID) bool {
	return *s.mayOwn && p == PermCreateUserToken
}

type userTokens struct {
	uc       UseCases
	repo     Repository
	subjects *concurrent.RWMap[Plaintext, authenticated]
	users    map[user.ID]user.Subject
}

func newUserTokens(t *testing.T) userTokens {
	t.Helper()
	var mutex sync.Mutex
	repo := data.NewNotifyRepository(nil, Repository(json.NewSloppyJSONRepository[Token](mem.NewBlobStore("tokens"))))
	rdb := option.Must(rebac.NewDB(mem.NewBlobStore("rebac")))
	reverse := &concurrent.RWMap[Hash, ID]{}
	f := userTokens{repo: repo, subjects: &concurrent.RWMap[Plaintext, authenticated]{}, users: map[user.ID]user.Subject{}}
	repo.AddDeletedObserver(func(_ data.Repository[Token, ID], deleted data.Deleted[ID]) error {
		f.subjects.DeleteFunc(func(_ Plaintext, a authenticated) bool { return a.token == deleted.ID })
		reverse.DeleteFunc(func(_ Hash, id ID) bool { return id == deleted.ID })
		return nil
	})
	fromUser := func(_ permission.Auditable, id user.ID) (option.Opt[user.Subject], error) {
		if s, ok := f.users[id]; ok {
			return option.Some(s), nil
		}
		return option.None[user.Subject](), nil
	}
	anon := func() user.Subject { return invalidSubject{} }

	f.uc = UseCases{
		Create:              NewCreate(&mutex, repo, user.Argon2IdMin, reverse, rdb),
		CreateUserToken:     NewCreateUserToken(&mutex, repo, user.Argon2IdMin, reverse),
		FindUserTokens:      NewFindUserTokens(repo),
		FindAll:             NewFindAll(repo),
		Delete:              NewDelete(&mutex, repo),
		Rotate:              NewRotate(&mutex, repo, user.Argon2IdMin, reverse, f.subjects),
		AuthenticateSubject: NewAuthenticateSubject(context.Background(), &mutex, repo, user.Argon2IdMin, reverse, fromUser, f.subjects, anon, nil, rdb),
	}
	return f
}

// user is a user with the permission to create tokens of their own.
func (f userTokens) user(id user.ID) userSubject {
	s := userSubject{id: id, createOwn: true}
	f.users[id] = s
	return s
}

// tomorrow is the date of tomorrow.
func tomorrow() xtime.Date {
	next := time.Now().AddDate(0, 0, 1)
	return xtime.Date{Day: next.Day(), Month: next.Month(), Year: next.Year()}
}

func (f userTokens) mine(t *testing.T, s user.Subject) []Token {
	t.Helper()
	var res []Token
	for tok, err := range f.uc.FindUserTokens(s) {
		if err != nil {
			t.Fatal(err)
		}
		res = append(res, tok)
	}
	return res
}

// A user without any permission creates a token, which authenticates as that user, and sees, rotates and deletes
// only their own tokens.
func TestCreateUserTokenActsAsUser(t *testing.T) {
	f := newUserTokens(t)
	alice, bob := f.user("alice"), f.user("bob")

	id, plain, err := f.uc.CreateUserToken(alice, UserCreationData{Name: " script "})
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) < 16 {
		t.Fatalf("the plaintext is too short: %q", plain)
	}

	s, err := f.uc.AuthenticateSubject(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Valid() || s.ID() != alice.ID() {
		t.Fatalf("the token must authenticate as alice, got %v", s.ID())
	}

	mine := f.mine(t, alice)
	if len(mine) != 1 || mine[0].ID != id || mine[0].Name != "script" || mine[0].TokenHash == nil {
		t.Fatalf("alice must see her token: %+v", mine)
	}
	if len(f.mine(t, bob)) != 0 {
		t.Fatal("bob must not see the token of alice")
	}

	if _, _, err := f.uc.CreateUserToken(bob, UserCreationData{}); err != nil {
		t.Fatal(err)
	}
	if bobs := f.mine(t, bob); len(bobs) != 1 || bobs[0].Name != DefaultUserTokenName {
		t.Fatalf("a token without a name gets the default name: %+v", bobs)
	}
	if _, err := f.uc.Rotate(bob, id); !errors.Is(err, user.PermissionDeniedErr) {
		t.Fatalf("bob must not rotate the token of alice: %v", err)
	}
	if err := f.uc.Delete(bob, id); !errors.Is(err, user.PermissionDeniedErr) {
		t.Fatalf("bob must not delete the token of alice: %v", err)
	}

	fresh, err := f.uc.Rotate(alice, id)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := f.uc.AuthenticateSubject(plain); s.Valid() {
		t.Error("the old plaintext must be invalid after the rotation")
	}
	if s, _ := f.uc.AuthenticateSubject(fresh); !s.Valid() || s.ID() != alice.ID() {
		t.Error("the rotated token must still authenticate as alice")
	}

	if err := f.uc.Delete(alice, id); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.uc.AuthenticateSubject(fresh); s.Valid() {
		t.Error("the plaintext must be invalid after the deletion")
	}
	if len(f.mine(t, alice)) != 0 {
		t.Error("the deleted token must be gone")
	}
}

// Neither the anonymous subject nor a token with rights of its own creates a token of a user: the ID of such a
// token names the token and no user.
func TestCreateUserTokenNeedsUser(t *testing.T) {
	f := newUserTokens(t)

	_, plain, err := f.uc.Create(user.SU(), CreationData{Name: "service", Permissions: []permission.ID{PermCreate}})
	if err != nil {
		t.Fatal(err)
	}
	service, err := f.uc.AuthenticateSubject(plain)
	if err != nil || !service.Valid() {
		t.Fatalf("premise: the service token authenticates: %v", err)
	}

	for name, s := range map[string]user.Subject{"anonymous": invalidSubject{}, "service token": service.(user.Subject)} {
		if _, _, err := f.uc.CreateUserToken(s, UserCreationData{Name: "x"}); !errors.Is(err, user.InvalidSubjectErr) {
			t.Errorf("%s must not create a token of a user: %v", name, err)
		}
		for _, err := range f.uc.FindUserTokens(s) {
			if !errors.Is(err, user.InvalidSubjectErr) {
				t.Errorf("%s must not list tokens of a user: %v", name, err)
			}
		}
	}

	for tok, err := range f.uc.FindAll(user.SU()) {
		if err != nil {
			t.Fatal(err)
		}
		if tok.Impersonation.IsSome() {
			t.Fatalf("no token of a user may have been created: %+v", tok)
		}
	}
}

// A token of a user is no longer valid from its ValidUntil day on: the user subject knows nothing of the expiry, so it
// is checked on every authentication, also when the subject comes from the in-memory lookup. A day before tomorrow is
// rejected, because it gives a token, which never works.
func TestUserTokenExpires(t *testing.T) {
	f := newUserTokens(t)
	alice := f.user("alice")
	today := xtime.DateNow()

	if _, _, err := f.uc.CreateUserToken(alice, UserCreationData{Name: "expired", ValidUntil: today}); !errors.Is(err, ErrExpiredValidUntil) {
		t.Fatalf("a token valid until today must be rejected: %v", err)
	}

	id, plain, err := f.uc.CreateUserToken(alice, UserCreationData{Name: "valid", ValidUntil: tomorrow()})
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := f.uc.AuthenticateSubject(plain); !s.Valid() || s.ID() != alice.ID() {
		t.Fatal("a token valid until tomorrow must authenticate")
	}

	// the day passes while the subject is in the lookup
	cached, ok := f.subjects.Get(plain)
	if !ok {
		t.Fatal("premise: the subject is in the lookup")
	}
	cached.validUntil = today
	f.subjects.Put(plain, cached)

	if s, _ := f.uc.AuthenticateSubject(plain); s.Valid() {
		t.Error("an expired token must not authenticate from the lookup")
	}

	// the day has passed before the first authentication, e.g. after a restart
	f.subjects.Clear()
	tok := option.Must(f.repo.FindByID(id)).Unwrap()
	tok.ValidUntil = today
	if err := f.repo.Save(tok); err != nil {
		t.Fatal(err)
	}

	if s, _ := f.uc.AuthenticateSubject(plain); s.Valid() {
		t.Error("an expired token must not authenticate")
	}

	if _, _, err := f.uc.CreateUserToken(alice, UserCreationData{Name: "open"}); err != nil {
		t.Fatal(err)
	}

	if names := slices.Collect(func(yield func(string) bool) {
		for tok := range f.uc.FindUserTokens(alice) {
			if !yield(tok.Name) {
				return
			}
		}
	}); len(names) != 2 {
		t.Errorf("expired tokens stay listed until the user deletes them: %v", names)
	}
}

// Tokens of one's own are an opt-in of the application: without nago.token.create_own, a user neither creates nor
// lists nor rotates them, and those they have no longer authenticate, also from the lookup. A rotation is as good as a
// new token. The user still deletes a token, which only takes access away. With the permission back, a token works
// again.
func TestCreateUserTokenNeedsPermission(t *testing.T) {
	f := newUserTokens(t)
	alice := f.user("alice")
	id, plain, err := f.uc.CreateUserToken(alice, UserCreationData{Name: "before"})
	if err != nil {
		t.Fatal(err)
	}

	// the subject of the lookup follows the permissions of the user like the one of user.SubjectFromUser
	mayOwn := true
	f.users[alice.ID()] = livePermission{userSubject: alice, mayOwn: &mayOwn}
	valid := func() bool {
		t.Helper()
		s, err := f.uc.AuthenticateSubject(plain)
		if err != nil {
			t.Fatal(err)
		}
		return s.Valid()
	}
	if !valid() || f.subjects.Len() != 1 {
		t.Fatal("premise: the token authenticates and is in the lookup")
	}

	// the permission is taken away
	alice.createOwn, mayOwn = false, false
	if valid() {
		t.Error("the token must not authenticate from the lookup without the permission")
	}
	f.subjects.Clear()
	if valid() {
		t.Error("the token must not authenticate without the permission")
	}
	mayOwn = true
	if !valid() {
		t.Error("the token must authenticate again with the permission")
	}
	mayOwn = false
	var denied user.PermissionDeniedError
	if _, _, err := f.uc.CreateUserToken(alice, UserCreationData{Name: "after"}); !errors.As(err, &denied) {
		t.Fatalf("a user without the permission must not create a token: %v", err)
	}

	for tok, err := range f.uc.FindUserTokens(alice) {
		if !errors.As(err, &denied) {
			t.Fatalf("a user without the permission must not list their tokens: %+v, %v", tok, err)
		}
	}

	if _, err := f.uc.Rotate(alice, id); !errors.As(err, &denied) {
		t.Fatalf("a user without the permission must not rotate their token: %v", err)
	}

	if err := f.uc.Delete(alice, id); err != nil {
		t.Fatalf("the user must still delete their token: %v", err)
	}
}

// Only the user rotates their token: the rotation shows the new plaintext, which would let an administrator act as
// the user. The administrator still deletes it. Counter row: a token with rights of its own, the administrator
// rotates.
func TestUserTokenOnlyOwnerRotates(t *testing.T) {
	f := newUserTokens(t)
	alice := f.user("alice")
	admin := userSubject{id: "admin", admin: true}
	f.users[admin.ID()] = admin

	id, plain, err := f.uc.CreateUserToken(alice, UserCreationData{Name: "script"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.uc.Rotate(admin, id); !errors.Is(err, user.PermissionDeniedErr) {
		t.Fatalf("an administrator must not rotate the token of a user: %v", err)
	}

	if s, _ := f.uc.AuthenticateSubject(plain); !s.Valid() || s.ID() != alice.ID() {
		t.Fatal("the refused rotation must not change the token")
	}

	serviceID, _, err := f.uc.Create(admin, CreationData{Name: "service"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.uc.Rotate(admin, serviceID); err != nil {
		t.Fatalf("counter row: an administrator rotates a token with rights of its own: %v", err)
	}

	if err := f.uc.Delete(admin, id); err != nil {
		t.Fatalf("an administrator must delete the token of a user: %v", err)
	}

	if s, _ := f.uc.AuthenticateSubject(plain); s.Valid() {
		t.Error("the deleted token must not authenticate")
	}
}
