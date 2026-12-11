// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package http_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/worldiety/option"

	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/std"
	http2 "go.wdy.de/nago/presentation/core/http"
)

// fakeSubject tells the subjects of the test apart.
type fakeSubject struct {
	user.Subject
	name string
}

// fakeSession is a session with or without a user.
type fakeSession struct {
	session.UserSession
	usr std.Option[user.ID]
}

func (s fakeSession) User() std.Option[user.ID] { return s.usr }

var errLoad = errors.New("the user store is gone")

// SubjectOf returns the subject, which HandleFuncSubject passes to its handler, but an error instead of status 500.
func TestNewSessionSubjectOf(t *testing.T) {
	anon := &fakeSubject{name: "anon"}
	alice := &fakeSubject{name: "alice"}

	sessions := map[session.ID]fakeSession{
		"without-user": {},
		"alice":        {usr: std.Some[user.ID]("alice")},
		"gone":         {usr: std.Some[user.ID]("gone")},
		"broken":       {usr: std.Some[user.ID]("broken")},
	}
	findSession := func(id session.ID) session.UserSession { return sessions[id] }
	subjectFromUser := func(_ permission.Auditable, id user.ID) (option.Opt[user.Subject], error) {
		switch id {
		case "alice":
			return option.Some[user.Subject](alice), nil
		case "broken":
			return option.None[user.Subject](), errLoad
		}
		return option.None[user.Subject](), nil
	}
	newAnon := func() user.Subject { return anon }
	sessionOf := func(r *http.Request) session.ID { return session.ID(r.Header.Get("X-Session")) }

	subjectOf := http2.NewSessionSubjectOf(sessionOf, findSession, subjectFromUser, newAnon)
	var seen user.Subject
	handler := http2.NewSessionSubjectHandlerFunc(sessionOf, findSession, subjectFromUser, newAnon, func(w http.ResponseWriter, r *http.Request, subject user.Subject) {
		seen = subject
	})

	for _, row := range []struct {
		session session.ID
		want    user.Subject
		err     bool
	}{
		{session: "", want: anon},
		{session: "without-user", want: anon},
		{session: "alice", want: alice},
		{session: "gone", want: anon},
		{session: "broken", err: true},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("X-Session", string(row.session))

		got, err := subjectOf(r)
		switch {
		case row.err && !errors.Is(err, errLoad):
			t.Errorf("%q: %v, %v, want the error of the user store", row.session, got, err)
		case !row.err && (err != nil || got != row.want):
			t.Errorf("%q: %v, %v, want %v", row.session, got, err, row.want)
		}

		// the handler gets the same subject, or responds with 500 without calling the handler
		seen = nil
		w := httptest.NewRecorder()
		handler(w, r)
		switch {
		case row.err && (w.Code != http.StatusInternalServerError || seen != nil):
			t.Errorf("%q: the handler responded %d and saw %v, want 500 without a call", row.session, w.Code, seen)
		case !row.err && seen != row.want:
			t.Errorf("%q: the handler saw %v, want %v", row.session, seen, row.want)
		}
	}
}
