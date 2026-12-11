// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"net/http"

	"go.wdy.de/nago/application/session"
	http2 "go.wdy.de/nago/presentation/core/http"
)

// HandleFunc allows for Nago instances to inject a http handler.
// The given handler will respond to any http method and only one can be registered.
// See also [Configurator.HandleMethod] to only register a handler for a specific method.
// Note, that this is not possible on non-server platforms like mobile applications.
func (c *Configurator) HandleFunc(pattern string, handler http.HandlerFunc) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.rawEndpoint = append(c.rawEndpoint, rawEndpoint{
		pattern: pattern,
		handler: handler,
	})
}

// HandleMethod allows for Nago instances to inject a http handler which ever responds to the given http method.
// See also [Configurator.HandleFunc].
func (c *Configurator) HandleMethod(method string, pattern string, handler http.HandlerFunc) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.rawEndpoint = append(c.rawEndpoint, rawEndpoint{
		method:  method,
		pattern: pattern,
		handler: handler,
	})
}

// HandleFuncSubject allows for Nago instances to inject a http handler which responds to the given http method.
// The handler will be wrapped by a session and user middleware.
// See also [Configurator.HandleFunc] and [Configurator.HandleMethod].
func (c *Configurator) HandleFuncSubject(pattern string, handler http2.SubjectHandlerFunc) error {
	modSessions, err := c.SessionManagement()
	if err != nil {
		return err
	}

	modUsers, err := c.UserManagement()
	if err != nil {
		return err
	}

	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.rawEndpoint = append(c.rawEndpoint, rawEndpoint{
		pattern: pattern,
		handler: http2.NewSessionSubjectHandlerFunc(
			c.sessionOfRequest,
			modSessions.UseCases.FindUserSessionByID,
			modUsers.UseCases.SubjectFromUser,
			modUsers.UseCases.GetAnonUser,
			handler,
		),
	})

	return nil
}

// SubjectOf returns the function, which returns the subject of the session of a request on demand, like
// [Configurator.HandleFuncSubject] passes it to its handler, e.g. for a handler registered with
// [Configurator.HandleFunc], which asks only for some requests. The same cookie counts, also the one of embedded
// pages, whose session never has a user, see [Configurator.EmbeddablePages]. Without a session or its user, it
// returns the anonymous user, and an error, if it cannot load the subject of the user, see [http2.SubjectOf]. Call it
// while configuring, because it sets up the management of sessions and users, and keep the function for the requests.
func (c *Configurator) SubjectOf() (http2.SubjectOf, error) {
	modSessions, err := c.SessionManagement()
	if err != nil {
		return nil, err
	}

	modUsers, err := c.UserManagement()
	if err != nil {
		return nil, err
	}

	return http2.NewSessionSubjectOf(
		c.sessionOfRequest,
		modSessions.UseCases.FindUserSessionByID,
		modUsers.UseCases.SubjectFromUser,
		modUsers.UseCases.GetAnonUser,
	), nil
}

// sessionOfRequest returns the session of a request to a handler of the application, see [Configurator.sessionIDOf].
// Unlike the page and the wire, it does not take a plain cookie over into the __Host- cookie.
func (c *Configurator) sessionOfRequest(r *http.Request) session.ID {
	id, _ := c.sessionIDOf(r)
	return session.ID(id)
}
