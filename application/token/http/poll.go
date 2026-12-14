// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package httptoken provides the endpoint, from which a client, e.g. a desktop application, gets the token, which a
// user allowed in the browser.
package httptoken

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.wdy.de/nago/application/token"
)

// PollPath is the path, at which an application serves [NewPollHandler].
const PollPath = "/api/nago/v1/token/poll"

// maxPollBody limits the body of a request, which has nothing but a secret.
const maxPollBody = 4 * 1024

// Status of a [PollResponse].
const (
	// StatusPending comes with 202 Accepted: there is no answer of the user (yet), poll again.
	StatusPending = "pending"
	// StatusApproved comes with 200 OK and the token.
	StatusApproved = "approved"
	// StatusDenied comes with 403 Forbidden: the user refused the request or may no longer allow it, e.g. because the
	// account has been disabled meanwhile.
	StatusDenied = "denied"
)

// PollRequest is the body of a request. The secret is part of the body and not of the address, because an address ends
// up in the logs of proxies.
type PollRequest struct {
	Secret token.Secret `json:"secret"`
}

// PollResponse is the body of a response with the status 200, 202 or 403.
type PollResponse struct {
	Status string `json:"status"`
	// Token is the bearer token of the user. It is only returned once.
	Token string `json:"token,omitempty"`
	// ValidUntil is the day like 2027-03-14, from which on the token is no longer valid.
	ValidUntil string `json:"validUntil,omitempty"`
	// User is the account, as which the token acts. A client shows it, e.g. "connected as …", because another account
	// than the expected one may have allowed the access.
	User *PollUser `json:"user,omitempty"`
}

// PollUser names the account of a [PollResponse].
type PollUser struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
}

// NewPollHandler answers a POST with a [PollRequest] by a [PollResponse]. Like any endpoint for a client without a
// session, it has no subject: the secret is the proof, see [token.RedeemSecret].
func NewPollHandler(redeem token.RedeemSecret) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		var req PollRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPollBody)).Decode(&req); err != nil {
			http.Error(w, "invalid body: a JSON object with a secret expected", http.StatusBadRequest)
			return
		}

		res, err := redeem(req.Secret)
		if err != nil {
			if errors.Is(err, token.ErrInvalidSecret) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}

			slog.Error("cannot redeem the token, which a user allowed a client", "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		status, body := http.StatusAccepted, PollResponse{Status: StatusPending}
		switch res.Status {
		case token.RedemptionApproved:
			status = http.StatusOK
			body = PollResponse{
				Status:     StatusApproved,
				Token:      string(res.Token),
				ValidUntil: res.ValidUntil.Format(time.DateOnly),
				User:       &PollUser{Name: res.UserName, Email: res.UserEmail},
			}
		case token.RedemptionDenied:
			status = http.StatusForbidden
			body = PollResponse{Status: StatusDenied}
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(body); err != nil {
			slog.Error("cannot write the response of a token poll", "err", err)
		}
	}
}
