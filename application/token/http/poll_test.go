// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package httptoken

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.wdy.de/nago/application/token"
	"go.wdy.de/nago/pkg/xtime"
)

func TestPollHandler(t *testing.T) {
	secret := strings.Repeat("s", 43)
	valid := `{"secret":"` + secret + `"}`
	approved := token.Redemption{Status: token.RedemptionApproved, Token: "plain", ValidUntil: xtime.Date{Day: 4, Month: 3, Year: 2027}, UserName: "Alice", UserEmail: "alice@example.com"}

	for name, tt := range map[string]struct {
		body       string
		res        token.Redemption
		err        error
		status     int
		wantBody   string
		wantNoCall bool
	}{
		"pending":        {body: valid, status: http.StatusAccepted, wantBody: `{"status":"pending"}`},
		"approved":       {body: valid, res: approved, status: http.StatusOK, wantBody: `{"status":"approved","token":"plain","validUntil":"2027-03-04","user":{"name":"Alice","email":"alice@example.com"}}`},
		"denied":         {body: valid, res: token.Redemption{Status: token.RedemptionDenied}, status: http.StatusForbidden, wantBody: `{"status":"denied"}`},
		"invalid secret": {body: `{}`, err: token.ErrInvalidSecret, status: http.StatusBadRequest, wantBody: token.ErrInvalidSecret.Error()},
		"no json":        {body: "secret=" + secret, status: http.StatusBadRequest, wantBody: "invalid body: a JSON object with a secret expected", wantNoCall: true},
		"too large":      {body: `{"secret":"` + strings.Repeat("s", maxPollBody) + `"}`, status: http.StatusBadRequest, wantBody: "invalid body: a JSON object with a secret expected", wantNoCall: true},
		"failure":        {body: valid, err: errors.New("disk of the server"), status: http.StatusInternalServerError, wantBody: "Internal Server Error"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			h := NewPollHandler(func(token.Secret) (token.Redemption, error) {
				calls++
				return tt.res, tt.err
			})

			rec := httptest.NewRecorder()
			h(rec, httptest.NewRequest(http.MethodPost, PollPath, strings.NewReader(tt.body)))
			if got := strings.TrimSpace(rec.Body.String()); rec.Code != tt.status || got != tt.wantBody {
				t.Errorf("expected %d %s, got %d %s", tt.status, tt.wantBody, rec.Code, got)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Error("a response with a token must not be cached")
			}
			if tt.wantNoCall != (calls == 0) {
				t.Errorf("unexpected number of redemptions: %d", calls)
			}
		})
	}
}
