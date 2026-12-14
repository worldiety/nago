// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package token

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/xtime"
)

// AuthorizationLifetime is the time, for which the answer of a user to the request of a client waits for the client,
// see [ApproveNonce]. A client gives up polling after that time.
const AuthorizationLifetime = 10 * time.Minute

// DefaultClientName names a client, which gives itself no name, see [ClientName].
const DefaultClientName = "Anwendung ohne Namen"

// maxClientName is the number of characters, which are shown and stored of the name of a client.
const maxClientName = 64

// Secret is a random value, which a client, e.g. a desktop application or a command line tool, creates to ask a user
// for a token in the browser. It never leaves the client, except to redeem the token, see [RedeemSecret]: the browser
// only gets its [Nonce]. It has 43 to 128 letters, digits or any of -._~ like the code verifier of PKCE (RFC 7636),
// e.g. 32 random bytes as base64url without padding.
type Secret string

// Valid reports whether the secret has the characters and the length of a secret. It cannot tell, whether it is
// random.
func (s Secret) Valid() bool {
	if len(s) < 43 || len(s) > 128 {
		return false
	}

	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("-._~", r):
		default:
			return false
		}
	}

	return true
}

// Nonce returns the nonce of the secret, which the client passes to the browser.
func (s Secret) Nonce() Nonce {
	sum := sha256.Sum256([]byte(s))
	return Nonce(base64.RawURLEncoding.EncodeToString(sum[:]))
}

// Nonce names the request of a client in the address of the page, on which the user answers it. It is the SHA-256 of
// the [Secret] as base64url without padding like the code challenge S256 of PKCE.
//
// security note: an address ends up in the history of the browser, the logs of proxies and the list of processes.
// Whoever reads the nonce there cannot redeem the token, because that requires the secret.
type Nonce string

// Valid reports whether the nonce is the encoding of a SHA-256.
func (n Nonce) Valid() bool {
	buf, err := base64.RawURLEncoding.Strict().DecodeString(string(n))
	return err == nil && len(buf) == sha256.Size
}

// ApprovalData is what a user allows a client, see [ApproveNonce].
type ApprovalData struct {
	// Name is the name, which the client gives itself, see [ClientName]. It becomes the name of the token.
	Name string
	// ValidUntil is the day, from which on the token is no longer valid, see [CheckAuthorizedUntil].
	ValidUntil xtime.Date
}

// ApproveNonce allows the client, which knows the [Secret] of the nonce, to redeem a token of the subject once and
// within [AuthorizationLifetime], see [RedeemSecret]. The token is the same as one of [CreateUserToken] and requires
// [PermCreateUserToken] as well, but its lifetime is limited, see [CheckAuthorizedUntil]. The answer is only kept in
// memory. A nonce, whose answer still waits for the client, is refused with [ErrNonceAnswered].
type ApproveNonce func(subject auth.Subject, nonce Nonce, data ApprovalData) error

// DenyNonce tells the client of the nonce, that the user refused its request. It requires [PermCreateUserToken] like
// [ApproveNonce].
type DenyNonce func(subject auth.Subject, nonce Nonce) error

// RedeemSecret returns the answer of the user to the request of the client, which knows the secret. An answer is
// returned once, then the nonce is gone. The token is created not before it is redeemed, so that its plaintext is
// never kept and no token is left, if the client gave up. There is no subject, the secret is the proof. Each token is
// announced by [ClientAuthorized].
type RedeemSecret func(secret Secret) (Redemption, error)

// Redemption is the result of [RedeemSecret].
type Redemption struct {
	Status RedemptionStatus
	// The others are only set for [RedemptionApproved].
	Token      Plaintext
	ValidUntil xtime.Date
	// UserName and UserEmail name the account, as which the token acts, so that the client can show it.
	//
	// security note: the nonce is no secret, so another user may have answered the request first, or the browser was
	// signed in to another account. The user only notices it, if the client shows the account.
	UserName  string
	UserEmail string
}

type RedemptionStatus int

const (
	// RedemptionPending says that there is no answer: the user has not answered yet, the answer has been redeemed
	// already or it was too old. These are not told apart, because only the client could know the difference.
	RedemptionPending RedemptionStatus = iota
	RedemptionApproved
	RedemptionDenied
)

var (
	// ErrInvalidNonce rejects the answer to a request, whose nonce is no [Nonce].
	ErrInvalidNonce = std.NewLocalizedError("Ungültige Anfrage", "Die Anfrage der Anwendung ist unvollständig oder beschädigt. Starten Sie den Vorgang in der Anwendung erneut.")
	// ErrInvalidSecret rejects a secret, which is no [Secret].
	ErrInvalidSecret = std.Error("invalid secret: 43 to 128 characters of A-Z, a-z, 0-9, -, ., _ and ~ expected")
	// ErrNonceAnswered rejects the second answer to the same request, as long as the first waits for the client.
	ErrNonceAnswered = std.NewLocalizedError("Anfrage bereits beantwortet", "Die Anfrage der Anwendung wurde bereits beantwortet. Starten Sie den Vorgang in der Anwendung erneut.")
	// ErrExpiredAuthorizedUntil rejects a token for a client, which would expire today or earlier.
	ErrExpiredAuthorizedUntil = std.NewLocalizedError("Ungültiges Ablaufdatum", "Ab dem gewählten Tag ist kein Zugriff mehr möglich. Wählen Sie einen Tag nach heute.")
	// ErrAuthorizedTooLong rejects a token for a client, which would never expire or later than [MaxAuthorizedUntil].
	ErrAuthorizedTooLong = std.NewLocalizedError("Ungültiges Ablaufdatum", "Wählen Sie ein Datum. Der Zugriff ist höchstens ein Jahr lang möglich.")
)

// DefaultAuthorizedUntil is the proposed expiry of a token for a client: today in three months.
func DefaultAuthorizedUntil() xtime.Date {
	return dateOf(time.Now().AddDate(0, 3, 0))
}

// MaxAuthorizedUntil is the latest expiry of a token for a client: today in a year.
func MaxAuthorizedUntil() xtime.Date {
	return dateOf(time.Now().AddDate(1, 0, 0))
}

// CheckAuthorizedUntil returns an error, if a token for a client must not expire at that day: the earliest is
// tomorrow, the latest [MaxAuthorizedUntil]. Unlike a token, which the user created on their own, it always expires.
func CheckAuthorizedUntil(validUntil xtime.Date) error {
	if validUntil.IsZero() || validUntil.After(MaxAuthorizedUntil()) {
		return ErrAuthorizedTooLong
	}

	if expired(validUntil) {
		return ErrExpiredAuthorizedUntil
	}

	return nil
}

// ClientName returns the name, which a client gives itself, as it is shown to the user and stored. Without a name, it
// is [DefaultClientName], so that the user finds the client by the same name everywhere.
//
// security note: anyone can put any name into the address of the page. Thus, it has no line breaks, no quotation marks,
// in which the page puts it, no invisible characters, e.g. those which reverse the direction of the text, no piles of
// combining characters, which cover the lines around, and a limited length, so that it cannot pass for a text of the
// page. It still proves nothing.
func ClientName(name string) string {
	marks := 0
	name = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			marks++
		} else {
			marks = 0
		}

		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r), unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r):
			return -1
		case unicode.Is(unicode.Quotation_Mark, r) && r != '\'' && r != '’':
			return -1
		case marks > 2: // e.g. Vietnamese has two on one letter
			return -1
		default:
			return r
		}
	}, strings.ToValidUTF8(name, ""))

	name = strings.Join(strings.Fields(name), " ")
	if runes := []rune(name); len(runes) > maxClientName {
		name = strings.TrimSpace(string(runes[:maxClientName-1])) + "…"
	}

	if name == "" {
		return DefaultClientName
	}

	return name
}

func dateOf(t time.Time) xtime.Date {
	return xtime.Date{Day: t.Day(), Month: t.Month(), Year: t.Year()}
}

// answer is the answer of a user to the request of a client.
type answer struct {
	user     user.ID
	approved bool
	data     ApprovalData
	at       time.Time
}

// answers holds the answers of the users, until the client asks for them or they are too old. They are only written
// by users with [PermCreateUserToken], so that nobody else can fill the memory.
type answers struct {
	mutex sync.Mutex
	// byNonce grows only by the answers of the last AuthorizationLifetime, see put.
	byNonce map[Nonce]answer
	now     func() time.Time
}

func newAnswers(now func() time.Time) *answers {
	return &answers{byNonce: map[Nonce]answer{}, now: now}
}

// put keeps the answer and reports false, if there is one already.
func (a *answers) put(nonce Nonce, ans answer) bool {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	ans.at = a.now()
	for n, other := range a.byNonce {
		if a.tooOld(other) {
			delete(a.byNonce, n)
		}
	}

	if _, ok := a.byNonce[nonce]; ok {
		return false
	}

	a.byNonce[nonce] = ans
	return true
}

// take returns the answer and removes it, so that also concurrent requests get it once.
func (a *answers) take(nonce Nonce) (answer, bool) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	ans, ok := a.byNonce[nonce]
	if !ok {
		return answer{}, false
	}

	delete(a.byNonce, nonce)
	return ans, !a.tooOld(ans)
}

// putBack keeps an answer again, which has been taken, but could not be delivered. It gets no more time.
func (a *answers) putBack(nonce Nonce, ans answer) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	if _, ok := a.byNonce[nonce]; !ok {
		a.byNonce[nonce] = ans
	}
}

func (a *answers) tooOld(ans answer) bool {
	return a.now().Sub(ans.at) > AuthorizationLifetime
}
