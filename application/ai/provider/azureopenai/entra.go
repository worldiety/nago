// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package azureopenai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// authority is the host of Microsoft Entra ID, which issues the tokens.
var authority = "https://login.microsoftonline.com/"

// renewBefore is how long before its expiry a token is renewed.
const renewBefore = 5 * time.Minute

// entraTransport puts a token of the service principal on every request. If the service refuses it, the token is
// renewed and the request is sent once more. So the OpenAI provider works against Azure as it is, without knowing
// anything about tokens.
type entraTransport struct {
	tokens *tokenSource
	base   http.RoundTripper
}

func newEntraTransport(cfg Settings, base http.RoundTripper) entraTransport {
	scope := strings.TrimSpace(cfg.Scope)
	if scope == "" {
		scope = DefaultScope
	}

	return entraTransport{
		base: base,
		tokens: &tokenSource{
			tenant:       strings.TrimSpace(cfg.TenantID),
			clientID:     strings.TrimSpace(cfg.ClientID),
			clientSecret: strings.TrimSpace(cfg.ClientSecret),
			scope:        scope,
			client:       &http.Client{Timeout: 30 * time.Second, Transport: base},
			now:          time.Now,
		},
	}
}

func (t entraTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := rewindable(req)
	if err != nil {
		return nil, err
	}

	for attempt := 0; ; attempt++ {
		token, err := t.tokens.Token(req.Context())
		if err != nil {
			return nil, err
		}

		r := req.Clone(req.Context())
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Del("api-key")
		if body != nil {
			if r.Body, err = body(); err != nil {
				return nil, err
			}
		}

		resp, err := t.base.RoundTrip(r)
		if err != nil || resp.StatusCode != http.StatusUnauthorized || attempt > 0 {
			return resp, err
		}

		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		t.tokens.Invalidate(token)
	}
}

// rewindable returns a function that yields the body anew for each attempt.
func rewindable(req *http.Request) (func() (io.ReadCloser, error), error) {
	if req.Body == nil || req.Body == http.NoBody {
		return nil, nil
	}

	if req.GetBody != nil {
		return req.GetBody, nil
	}

	buf, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("cannot read the request body: %w", err)
	}

	return func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(buf)), nil }, nil
}

// tokenSource gets the tokens of a service principal with the client credentials flow of Microsoft Entra ID and keeps
// each one, until it is about to expire.
type tokenSource struct {
	tenant       string
	clientID     string
	clientSecret string
	scope        string
	client       *http.Client
	now          func() time.Time

	mutex   sync.Mutex
	token   string
	expires time.Time
}

// errNoServicePrincipal tells, that the settings name neither an API key nor a complete service principal.
var errNoServicePrincipal = errors.New("the service principal needs a tenant id, a client id and a client secret")

// Token returns a valid token, which it gets anew, if it has none or it is about to expire.
func (s *tokenSource) Token(ctx context.Context) (string, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.token != "" && s.now().Before(s.expires.Add(-renewBefore)) {
		return s.token, nil
	}

	if s.tenant == "" || s.clientID == "" || s.clientSecret == "" {
		return "", errNoServicePrincipal
	}

	token, lifetime, err := s.fetch(ctx)
	if err != nil {
		return "", err
	}

	s.token, s.expires = token, s.now().Add(lifetime)
	return token, nil
}

// Invalidate forgets the token, which the service refused, unless it has been renewed already.
func (s *tokenSource) Invalidate(token string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.token == token {
		s.token = ""
	}
}

// fetch gets a token from the token endpoint of the tenant.
func (s *tokenSource) fetch(ctx context.Context) (string, time.Duration, error) {
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {s.clientID},
		"client_secret": {s.clientSecret},
		"scope":         {s.scope},
	}

	endpoint := strings.TrimRight(authority, "/") + "/" + url.PathEscape(s.tenant) + "/oauth2/v2.0/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("cannot get a token of Microsoft Entra ID: %w", err)
	}
	defer resp.Body.Close()

	buf, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", 0, fmt.Errorf("cannot get a token of Microsoft Entra ID: %w", err)
	}

	var res struct {
		AccessToken      string          `json:"access_token"`
		ExpiresIn        json.RawMessage `json:"expires_in"`
		Error            string          `json:"error"`
		ErrorDescription string          `json:"error_description"`
	}
	_ = json.Unmarshal(buf, &res)

	if resp.StatusCode/100 != 2 || res.AccessToken == "" {
		reason := strings.TrimSpace(res.Error + ": " + res.ErrorDescription)
		if res.Error == "" {
			reason = "status " + strconv.Itoa(resp.StatusCode)
		}
		return "", 0, fmt.Errorf("cannot get a token of Microsoft Entra ID: %s", reason)
	}

	return res.AccessToken, lifetimeOf(res.ExpiresIn), nil
}

// lifetimeOf returns the lifetime of a token in seconds, which is a number or a string, or an hour, if it is missing.
func lifetimeOf(raw json.RawMessage) time.Duration {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if seconds, err := strconv.Atoi(s); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}

	return time.Hour
}
