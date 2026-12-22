// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package spryng

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.wdy.de/nago/application/sms/message"
	"go.wdy.de/nago/application/sms/provider"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(Settings{Token: "secret"})
	c.base = srv.URL + "/v1"

	return c
}

func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestClient_Send(t *testing.T) {
	var got map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" || r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("unexpected request %s %s %v", r.Method, r.URL, r.Header)
		}

		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}

		// the shape of the documented example
		_, _ = io.WriteString(w, `{"id":"91646b0b","reference":"ref","credits":1.2,"scheduled_at":"2019-01-01T15:00:00+00:00","canceled_at":"","created_at":"2018-12-05T15:56:26+00:00","updated_at":"2018-12-05T15:56:26+00:00"}`)
	})

	for _, originator := range []string{"", "MyApp", "Joe Schmoe", "elf Zeichen", "31612345678", "12345678901234"} {
		resp, err := c.Send("ref", message.SendRequested{Recipient: 491701234567, Originator: message.Originator(originator), Body: "hello"})
		if err != nil || resp.Id != "91646b0b" {
			t.Fatalf("%q: unexpected response %+v %v", originator, resp, err)
		}

		if got["originator"] != originator || got["reference"] != "ref" || got["body"] != "hello" || got["recipients"].([]any)[0] != "491701234567" {
			t.Fatalf("unexpected request body %v", got)
		}
	}

	got = nil
	for _, originator := range []string{"zwölf Zeichn", "MyCompanyName", "123456789012345", "+31612345678"} {
		_, err := c.Send("ref", message.SendRequested{Originator: message.Originator(originator)})
		if !errors.Is(err, provider.ErrRejected) || got != nil {
			t.Fatalf("%q must be rejected without a request, got %v and %v", originator, err, got)
		}
	}
}

// TestClient_SendErrors checks what an error tells about the message: rejected for ever, not sent or unknown.
func TestClient_SendErrors(t *testing.T) {
	unknown := errors.New("unknown")
	tests := map[string]struct {
		handler http.HandlerFunc
		want    error
	}{
		"401": {respond(401, `{"message":"Unauthenticated."}`), provider.ErrRejected},
		"404": {respond(404, ""), provider.ErrRejected},
		"405": {respond(405, ""), provider.ErrRejected},
		"422": {respond(422, `{"message":"The given data was invalid."}`), provider.ErrRejected},
		"302": {func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}

			http.NotFound(w, r)
		}, unknown},
		"403":             {respond(403, ""), unknown},
		"408":             {respond(408, ""), unknown},
		"409":             {respond(409, ""), unknown},
		"429":             {respond(429, `{"message":"Too Many Attempts."}`), provider.ErrNotSent},
		"500":             {respond(500, ""), provider.ErrNotSent},
		"502":             {respond(502, ""), unknown},
		"503":             {respond(503, ""), provider.ErrNotSent},
		"504":             {respond(504, ""), unknown},
		"no json":         {respond(200, "<html>"), unknown},
		"no id":           {respond(200, "{}"), unknown},
		"lost connection": {func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) }, unknown},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := newTestClient(t, tt.handler).Send("ref", message.SendRequested{})
			if err == nil || errors.Is(err, provider.ErrRejected) != (tt.want == provider.ErrRejected) || errors.Is(err, provider.ErrNotSent) != (tt.want == provider.ErrNotSent) {
				t.Fatalf("expected %v, got %v", tt.want, err)
			}
		})
	}

	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c := NewClient(Settings{})
	c.base = srv.URL
	if _, err := c.Send("ref", message.SendRequested{}); !errors.Is(err, provider.ErrNotSent) {
		t.Fatalf("nothing has been sent without a connection, got %v", err)
	}
}

func TestClient_FindByReference(t *testing.T) {
	tests := map[string]struct {
		handler http.HandlerFunc
		id      string
		err     bool
	}{
		"found among others":     {respond(200, `{"last_page":1,"data":[{"id":"1","reference":"ref2"},{"id":"2","reference":"ref"}]}`), "2", false},
		"only others":            {respond(200, `{"last_page":1,"data":[{"id":"1","reference":"ref2"}]}`), "", false},
		"none":                   {respond(200, `{"last_page":1,"data":[]}`), "", false},
		"maybe on the next page": {respond(200, `{"last_page":2,"data":[{"id":"1","reference":"ref2"}]}`), "", true},
		"no list":                {respond(200, `{}`), "", true},
		"no json":                {respond(200, `<html>`), "", true},
		"error":                  {respond(503, ``), "", true},
		"not authorized":         {respond(401, ``), "", true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/messages" || r.URL.Query().Get("filters[reference]") != "ref" || r.URL.Query().Get("limit") != "100" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}

				tt.handler(w, r)
			})

			opt, err := c.FindByReference("ref")
			if (err != nil) != tt.err || opt.UnwrapOr(SMSResponse{}).Id != tt.id {
				t.Fatalf("expected %q, got %+v %v", tt.id, opt, err)
			}
		})
	}
}
