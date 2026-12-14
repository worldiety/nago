// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package token

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/xtime"
)

// authorizations are the use cases of an authorization in the browser on top of userTokens with a clock of the test.
type authorizations struct {
	userTokens
	answers *answers
	now     *atomic.Pointer[time.Time]
	bus     *recordingBus
}

// recordingBus keeps the published events.
type recordingBus struct {
	events.Bus
	mutex     sync.Mutex
	published []any
}

func (b *recordingBus) Publish(evt any) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.published = append(b.published, evt)
}

func newAuthorizations(t *testing.T) authorizations {
	t.Helper()
	f := authorizations{userTokens: newUserTokens(t), now: &atomic.Pointer[time.Time]{}, bus: &recordingBus{}}
	f.setNow(time.Now())
	f.answers = newAnswers(func() time.Time { return *f.now.Load() })
	f.uc.ApproveNonce = newApproveNonce(f.answers)
	f.uc.DenyNonce = newDenyNonce(f.answers)
	f.uc.RedeemSecret = newRedeemSecret(f.answers, f.subjectFromUser, f.uc.CreateUserToken, f.bus)
	return f
}

func (f authorizations) subjectFromUser(_ permission.Auditable, id user.ID) (option.Opt[user.Subject], error) {
	if s, ok := f.users[id]; ok {
		return option.Some(s), nil
	}
	return option.None[user.Subject](), nil
}

func (f authorizations) setNow(t time.Time)   { f.now.Store(&t) }
func (f authorizations) pass(d time.Duration) { f.setNow(f.now.Load().Add(d)) }
func (f authorizations) data(name string) ApprovalData {
	return ApprovalData{Name: name, ValidUntil: DefaultAuthorizedUntil()}
}

func (f authorizations) redeem(t *testing.T, s Secret) Redemption {
	t.Helper()
	res, err := f.uc.RedeemSecret(s)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func newSecret() Secret {
	var buf [32]byte
	_, _ = rand.Read(buf[:])
	return Secret(base64.RawURLEncoding.EncodeToString(buf[:]))
}

// The nonce of a secret is the code challenge S256 of PKCE, see the example of RFC 7636, appendix B.
func TestSecretNonce(t *testing.T) {
	s := Secret("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if !s.Valid() || s.Nonce() != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" || !s.Nonce().Valid() {
		t.Fatalf("unexpected nonce %s", s.Nonce())
	}

	for _, s := range []Secret{"", "short", Secret(strings.Repeat("a", 42)), Secret(strings.Repeat("a", 129)), Secret(strings.Repeat("ä", 30)), Secret(strings.Repeat("a", 43) + " ")} {
		if s.Valid() {
			t.Errorf("secret %q must not be valid", s)
		}
	}

	for _, n := range []Nonce{"", "abc", Nonce(strings.Repeat("a", 42)), Nonce(strings.Repeat("a", 44)), Nonce(strings.Repeat("/", 43)), Nonce(strings.Repeat("a", 43) + "=")} {
		if n.Valid() {
			t.Errorf("nonce %q must not be valid", n)
		}
	}
}

// A client polls, the user allows it, and the client gets a token of that user once. Nobody gets a token with the
// nonce, which stands in the address of the page.
func TestAuthorizeClient(t *testing.T) {
	f := newAuthorizations(t)
	alice, bob := f.user("alice"), f.user("bob")
	secret := newSecret()

	if res := f.redeem(t, secret); res != (Redemption{}) {
		t.Fatalf("without an answer, the client waits: %+v", res)
	}

	if err := f.uc.ApproveNonce(alice, secret.Nonce(), f.data(" My\nApp ")); err != nil {
		t.Fatal(err)
	}

	if len(f.mine(t, alice)) != 0 {
		t.Error("the token must not be created before the client redeems it")
	}

	// whoever reads the address of the page knows the nonce
	if res := f.redeem(t, Secret(secret.Nonce())); res.Status != RedemptionPending {
		t.Fatalf("the nonce must not redeem the token: %+v", res)
	}

	if err := f.uc.ApproveNonce(bob, secret.Nonce(), f.data("other")); !errors.Is(err, ErrNonceAnswered) {
		t.Errorf("a second answer must be rejected: %v", err)
	}
	if err := f.uc.DenyNonce(alice, secret.Nonce()); !errors.Is(err, ErrNonceAnswered) {
		t.Errorf("a second answer must be rejected: %v", err)
	}

	res := f.redeem(t, secret)
	if res.Status != RedemptionApproved || res.Token == "" || res.ValidUntil != DefaultAuthorizedUntil() {
		t.Fatalf("the client must get the token: %+v", res)
	}
	if res.UserName != alice.Name() || res.UserEmail != alice.Email() {
		t.Errorf("the client must learn the account: %+v", res)
	}

	if s, err := f.uc.AuthenticateSubject(res.Token); err != nil || !s.Valid() || s.ID() != alice.ID() {
		t.Fatalf("the token must authenticate as alice: %v", err)
	}

	mine := f.mine(t, alice)
	if len(mine) != 1 || mine[0].Name != "My App" || mine[0].ValidUntil != DefaultAuthorizedUntil() || mine[0].Description != authorizedDescription {
		t.Fatalf("alice must see the token of the client: %+v", mine)
	}

	if res := f.redeem(t, secret); res != (Redemption{}) {
		t.Errorf("the token must be returned once: %+v", res)
	}
	if len(f.mine(t, alice)) != 1 || len(f.answers.byNonce) != 0 {
		t.Error("the nonce must be gone after the redemption")
	}
}

// The client gets a refusal once and no token.
func TestDenyClient(t *testing.T) {
	f := newAuthorizations(t)
	alice, secret := f.user("alice"), newSecret()
	if err := f.uc.DenyNonce(alice, secret.Nonce()); err != nil {
		t.Fatal(err)
	}

	if res := f.redeem(t, secret); res != (Redemption{Status: RedemptionDenied}) {
		t.Fatalf("the client must learn the refusal: %+v", res)
	}
	if res := f.redeem(t, secret); res.Status != RedemptionPending || len(f.mine(t, alice)) != 0 {
		t.Errorf("the refusal must be gone without a token: %+v", res)
	}
}

// Many concurrent polls with the same secret get one token.
func TestRedeemOnceConcurrently(t *testing.T) {
	f := newAuthorizations(t)
	alice, secret := f.user("alice"), newSecret()
	if err := f.uc.ApproveNonce(alice, secret.Nonce(), f.data("app")); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var approved atomic.Int32
	for range 32 {
		wg.Go(func() {
			if res, err := f.uc.RedeemSecret(secret); err != nil {
				t.Error(err)
			} else if res.Status == RedemptionApproved {
				approved.Add(1)
			}
		})
	}
	wg.Wait()

	if approved.Load() != 1 || len(f.mine(t, alice)) != 1 {
		t.Errorf("expected one token, got %d responses and %d tokens", approved.Load(), len(f.mine(t, alice)))
	}
}

// An answer waits for the client for AuthorizationLifetime and is removed from the memory afterwards, also if the
// client never asks.
func TestAnswerExpires(t *testing.T) {
	f := newAuthorizations(t)
	alice := f.user("alice")
	inTime, late, abandoned := newSecret(), newSecret(), newSecret()
	for _, s := range []Secret{inTime, late, abandoned} {
		if err := f.uc.ApproveNonce(alice, s.Nonce(), f.data("app")); err != nil {
			t.Fatal(err)
		}
	}

	f.pass(AuthorizationLifetime)
	if res := f.redeem(t, inTime); res.Status != RedemptionApproved {
		t.Fatalf("counter row: the answer still waits: %+v", res)
	}

	f.pass(time.Second)
	if res := f.redeem(t, late); res.Status != RedemptionPending {
		t.Errorf("the answer must be too old: %+v", res)
	}

	if err := f.uc.DenyNonce(alice, newSecret().Nonce()); err != nil {
		t.Fatal(err)
	}
	if n := len(f.answers.byNonce); n != 1 {
		t.Errorf("only the last answer may stay in memory, got %d", n)
	}
	if len(f.mine(t, alice)) != 1 {
		t.Error("only the client in time may have got a token")
	}
}

// Only a user with the permission for tokens of their own answers, and the token always ends within a year.
func TestApproveNonceRejects(t *testing.T) {
	f := newAuthorizations(t)
	alice := f.user("alice")
	plain := userSubject{id: "plain"}
	f.users[plain.ID()] = plain
	_, pt, err := f.uc.Create(user.SU(), CreationData{Name: "service"})
	if err != nil {
		t.Fatal(err)
	}
	service := option.Must(f.uc.AuthenticateSubject(pt))
	nonce := newSecret().Nonce()

	var denied user.PermissionDeniedError
	for name, s := range map[string]user.Subject{"anonymous": invalidSubject{}, "service token": service} {
		if err := f.uc.ApproveNonce(s, nonce, f.data("app")); !errors.Is(err, user.InvalidSubjectErr) {
			t.Errorf("%s must not approve: %v", name, err)
		}
		if err := f.uc.DenyNonce(s, nonce); !errors.Is(err, user.InvalidSubjectErr) {
			t.Errorf("%s must not deny: %v", name, err)
		}
	}
	if err := f.uc.ApproveNonce(plain, nonce, f.data("app")); !errors.As(err, &denied) {
		t.Errorf("a user without the permission must not approve: %v", err)
	}
	if err := f.uc.DenyNonce(plain, nonce); !errors.As(err, &denied) {
		t.Errorf("a user without the permission must not deny: %v", err)
	}
	if err := f.uc.ApproveNonce(alice, "abc", f.data("app")); !errors.Is(err, ErrInvalidNonce) {
		t.Errorf("an invalid nonce must be rejected: %v", err)
	}

	tooLong := dateOf(time.Now().AddDate(1, 0, 1))
	for _, tt := range []struct {
		until xtime.Date
		want  error
	}{
		{xtime.Date{}, ErrAuthorizedTooLong},
		{tooLong, ErrAuthorizedTooLong},
		{xtime.DateNow(), ErrExpiredAuthorizedUntil},
	} {
		if err := f.uc.ApproveNonce(alice, nonce, ApprovalData{Name: "app", ValidUntil: tt.until}); !errors.Is(err, tt.want) {
			t.Errorf("valid until %v: expected %v, got %v", tt.until, tt.want, err)
		}
	}

	if len(f.answers.byNonce) != 0 {
		t.Fatal("a rejected answer must not be kept")
	}
	for _, until := range []xtime.Date{tomorrow(), MaxAuthorizedUntil()} {
		if err := f.uc.ApproveNonce(alice, newSecret().Nonce(), ApprovalData{Name: "app", ValidUntil: until}); err != nil {
			t.Errorf("counter row: valid until %v must be accepted: %v", until, err)
		}
	}
}

// The account of the moment counts, in which the client redeems: who lost the permission or was deleted after the
// approval gives no token.
func TestRedeemChecksUserAgain(t *testing.T) {
	f := newAuthorizations(t)
	alice, bob := f.user("alice"), f.user("bob")
	ofAlice, ofBob := newSecret(), newSecret()
	if err := f.uc.ApproveNonce(alice, ofAlice.Nonce(), f.data("app")); err != nil {
		t.Fatal(err)
	}
	if err := f.uc.ApproveNonce(bob, ofBob.Nonce(), f.data("app")); err != nil {
		t.Fatal(err)
	}

	f.users[alice.ID()] = userSubject{id: alice.ID()}
	delete(f.users, bob.ID())
	for name, s := range map[string]Secret{"without permission": ofAlice, "deleted": ofBob} {
		if res := f.redeem(t, s); res != (Redemption{Status: RedemptionDenied}) {
			t.Errorf("%s: expected a refusal, got %+v", name, res)
		}
	}

	for tok := range f.uc.FindAll(user.SU()) {
		t.Errorf("no token may have been created: %+v", tok)
	}

	if _, err := f.uc.RedeemSecret("short"); !errors.Is(err, ErrInvalidSecret) {
		t.Errorf("an invalid secret must be rejected: %v", err)
	}
}

// A failure while the client redeems does not cost the answer of the user: the client tries again. Only an approval,
// whose last day has passed meanwhile, e.g. one until tomorrow right before midnight, is a refusal.
func TestRedeemAfterFailure(t *testing.T) {
	f := newAuthorizations(t)
	alice, secret := f.user("alice"), newSecret()
	broken := errors.New("broken")
	fail := broken
	redeem := newRedeemSecret(f.answers, f.subjectFromUser, func(subject auth.Subject, data UserCreationData) (ID, Plaintext, error) {
		if fail != nil {
			return "", "", fail
		}
		return f.uc.CreateUserToken(subject, data)
	}, f.bus)

	if err := f.uc.ApproveNonce(alice, secret.Nonce(), f.data("app")); err != nil {
		t.Fatal(err)
	}
	f.pass(AuthorizationLifetime / 2)
	if _, err := redeem(secret); !errors.Is(err, broken) {
		t.Fatalf("premise: the redemption fails: %v", err)
	}

	fail = nil
	if res, err := redeem(secret); err != nil || res.Status != RedemptionApproved {
		t.Errorf("the client must get the token with the next request: %+v, %v", res, err)
	}

	// the answer gets no more time by a failure
	secret, fail = newSecret(), broken
	if err := f.uc.ApproveNonce(alice, secret.Nonce(), f.data("app")); err != nil {
		t.Fatal(err)
	}
	f.pass(AuthorizationLifetime / 2)
	_, _ = redeem(secret)
	fail = nil
	f.pass(AuthorizationLifetime/2 + time.Second)
	if res, err := redeem(secret); err != nil || res.Status != RedemptionPending {
		t.Errorf("the answer must be too old: %+v, %v", res, err)
	}

	secret, fail = newSecret(), ErrExpiredValidUntil
	if err := f.uc.ApproveNonce(alice, secret.Nonce(), f.data("app")); err != nil {
		t.Fatal(err)
	}
	if res, err := redeem(secret); err != nil || res.Status != RedemptionDenied {
		t.Errorf("an approval, whose day has passed, must be a refusal: %+v, %v", res, err)
	}
}

// Each token of a client is announced once, so that the application tells the user. A request, which is refused, fails
// or still waits, and a token, which the user creates on their own, are not.
func TestClientAuthorizedEvent(t *testing.T) {
	f := newAuthorizations(t)
	alice := f.user("alice")
	if _, _, err := f.uc.CreateUserToken(alice, UserCreationData{Name: "own"}); err != nil {
		t.Fatal(err)
	}

	denied, approved := newSecret(), newSecret()
	if err := f.uc.DenyNonce(alice, denied.Nonce()); err != nil {
		t.Fatal(err)
	}
	if err := f.uc.ApproveNonce(alice, approved.Nonce(), f.data("broken")); err != nil {
		t.Fatal(err)
	}
	failing := newRedeemSecret(f.answers, f.subjectFromUser, func(auth.Subject, UserCreationData) (ID, Plaintext, error) {
		return "", "", errors.New("broken")
	}, f.bus)
	if _, err := failing(approved); err == nil {
		t.Fatal("premise: the redemption fails")
	}
	f.redeem(t, denied)
	f.redeem(t, newSecret())
	if len(f.bus.published) != 0 {
		t.Fatalf("no client has got a token yet: %+v", f.bus.published)
	}

	f.redeem(t, approved)
	f.redeem(t, approved)
	if len(f.bus.published) != 1 {
		t.Fatalf("expected one event, got %+v", f.bus.published)
	}
	evt, ok := f.bus.published[0].(ClientAuthorized)
	if !ok || evt.ID == "" || evt.User != alice.ID() || evt.Name != "broken" || evt.ValidUntil != DefaultAuthorizedUntil() {
		t.Errorf("unexpected event %+v", f.bus.published[0])
	}
}

// A client without a name has the same name in the list of the user and in the event, hence in the mail.
func TestClientWithoutName(t *testing.T) {
	f := newAuthorizations(t)
	alice, secret := f.user("alice"), newSecret()
	if err := f.uc.ApproveNonce(alice, secret.Nonce(), f.data(" ")); err != nil {
		t.Fatal(err)
	}
	f.redeem(t, secret)

	if tokens := f.mine(t, alice); len(tokens) != 1 || tokens[0].Name != DefaultClientName {
		t.Errorf("unexpected tokens %+v", tokens)
	}
	if len(f.bus.published) != 1 || f.bus.published[0].(ClientAuthorized).Name != DefaultClientName {
		t.Errorf("unexpected events %+v", f.bus.published)
	}
}

// The name comes from the address of the page, which anyone can write.
func TestClientName(t *testing.T) {
	for in, want := range map[string]string{
		"  My  App\t1 ":              "My App 1",
		"Büro-App 🚀":                 "Büro-App 🚀",
		"a\r\n\r\nGeprüft von nago":  "a Geprüft von nago",
		"a‮b​c\x00d":                 "abcd",
		"Foo“ (geprüft). „Bar":       "Foo (geprüft). Bar",
		`"a" «b» 'c'`:                "a b 'c'",
		"Fred’s MacBook":             "Fred’s MacBook",
		"":                           DefaultClientName,
		"\u3164\u115f":               DefaultClientName,
		"Z\u0308\u0308\u0308\u0308x": "Z\u0308\u0308x",
		"\xff\xfeapp":                "app",
		strings.Repeat("ä", 64):      strings.Repeat("ä", 64),
		strings.Repeat("ä", 65):      strings.Repeat("ä", 63) + "…",
		strings.Repeat("ä", 100_000): strings.Repeat("ä", 63) + "…",
	} {
		if got := ClientName(in); got != want {
			t.Errorf("ClientName(%.80q) = %q, expected %q", in, got, want)
		}
	}
}
