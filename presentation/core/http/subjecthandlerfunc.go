// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package http

import (
	"fmt"
	"log/slog"
	"net/http"

	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
)

type SubjectHandlerFunc func(w http.ResponseWriter, r *http.Request, subject auth.Subject)

// NewSubjectHandlerFunc creates a new SubjectHandlerFunc which always injects a subject. It is an invalid anon user or
// a valid user subject authenticated by its cookie. Eventually we will also support token based
// authentication.
//
// It prefers the session cookie of https, but falls back to the one of plain http, which another application of the
// same site may have set. Use [go.wdy.de/nago/application.Configurator.HandleFuncSubject] instead, which knows
// whether the request came through https.
func NewSubjectHandlerFunc(findSession session.FindUserSessionByID, subjectFromUser user.SubjectFromUser, newAnon user.GetAnonUser, fn SubjectHandlerFunc) http.HandlerFunc {
	return NewSessionSubjectHandlerFunc(func(r *http.Request) session.ID {
		for _, name := range []string{"__Host-wdy-ora-access", "wdy-ora-access"} {
			if cookie, err := r.Cookie(name); err == nil && cookie.Value != "" {
				return session.ID(cookie.Value)
			}
		}

		return ""
	}, findSession, subjectFromUser, newAnon, fn)
}

// NewSessionSubjectHandlerFunc is like [NewSubjectHandlerFunc], but takes the session id of the request from the
// given function. An empty id is anonymous.
func NewSessionSubjectHandlerFunc(sessionOf func(r *http.Request) session.ID, findSession session.FindUserSessionByID, subjectFromUser user.SubjectFromUser, newAnon user.GetAnonUser, fn SubjectHandlerFunc) http.HandlerFunc {
	subjectOf := NewSessionSubjectOf(sessionOf, findSession, subjectFromUser, newAnon)
	return func(w http.ResponseWriter, r *http.Request) {
		subject, err := subjectOf(r)
		if err != nil {
			slog.Error("failed to load subject for user", "error", err)
			http.Error(w, "failed to load subject for user", http.StatusInternalServerError)
			return
		}

		fn(w, r, subject)
	}
}

// SubjectOf returns the subject of the session of a request on demand, e.g. only for some requests of a handler, see
// [go.wdy.de/nago/application.Configurator.SubjectOf]. Without a session, or if its session has no user, it is the
// anonymous user. A subject, which is not valid, e.g. of a disabled user, is returned as it is. An error tells, that
// the subject of the user of the session could not be loaded.
type SubjectOf func(r *http.Request) (auth.Subject, error)

// NewSessionSubjectOf returns the subject of the session of a request like [NewSessionSubjectHandlerFunc] passes it to
// its handler, but returns an error instead of a response with status 500.
func NewSessionSubjectOf(sessionOf func(r *http.Request) session.ID, findSession session.FindUserSessionByID, subjectFromUser user.SubjectFromUser, newAnon user.GetAnonUser) SubjectOf {
	return func(r *http.Request) (auth.Subject, error) {
		sessionID := sessionOf(r)
		if sessionID == "" {
			return newAnon(), nil
		}

		optUsr := findSession(sessionID).User()
		if optUsr.IsNone() {
			return newAnon(), nil
		}

		optSubject, err := subjectFromUser(nil, optUsr.Unwrap())
		if err != nil {
			return nil, fmt.Errorf("cannot load the subject of user %s: %w", optUsr.Unwrap(), err)
		}

		if optSubject.IsNone() {
			return newAnon(), nil
		}

		return optSubject.Unwrap(), nil
	}
}
