// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package azureopenai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
)

const answer = `{"id":"resp_1","status":"completed","model":"gpt-6.2-sol-2026-10-01","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello","annotations":[]}]}],"usage":{"input_tokens":3,"output_tokens":1}}`

func hello(m model.ID) completion.Options {
	return completion.Options{Model: m, Temperature: option.Some(0.3), Messages: []completion.Message{{Role: completion.User, Content: []completion.Content{completion.Text{Text: "hi"}}}}}
}

func TestBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"":                                    "",
		"https://res.openai.azure.com":        "https://res.openai.azure.com/openai/v1",
		" https://res.openai.azure.com/ ":     "https://res.openai.azure.com/openai/v1",
		"https://res.openai.azure.com/openai": "https://res.openai.azure.com/openai/v1",
		"https://res.openai.azure.com/openai/v1/":     "https://res.openai.azure.com/openai/v1",
		"https://res.services.ai.azure.com/openai/v1": "https://res.services.ai.azure.com/openai/v1",
	} {
		if got := BaseURL(in); got != want {
			t.Errorf("BaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDeploymentNames(t *testing.T) {
	got := DeploymentNames(" prod-chat \r\nmini, prod-chat\n\n,reasoner ")
	if !slices.Equal(got, []string{"prod-chat", "mini", "reasoner"}) {
		t.Fatalf("unexpected names %v", got)
	}
}

// The provider authenticates with the api-key header, offers the deployments as models, which read images and PDFs,
// assumes that a deployment reasons, because its name does not tell the model, and uploads with the purpose
// assistants.
func TestProviderWithAPIKey(t *testing.T) {
	var mutex sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("api-key") != "azure-key" || r.Header.Get("Authorization") != "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/openai/v1/responses":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mutex.Lock()
			bodies = append(bodies, body)
			mutex.Unlock()
			_, _ = io.WriteString(w, answer)
		case "/openai/v1/files":
			if err := r.ParseMultipartForm(1 << 20); err != nil || r.FormValue("purpose") != "assistants" {
				t.Errorf("the upload must have the purpose assistants, got %q (%v)", r.FormValue("purpose"), err)
			}
			_, _ = io.WriteString(w, `{"id":"assistant-file-1","object":"file","bytes":4,"created_at":1700000000,"filename":"offer.pdf","purpose":"assistants"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	p := NewProvider("azure", Settings{Endpoint: srv.URL, APIKey: "azure-key", Deployments: "prod-chat\nmini"})
	comps := p.Completions().Unwrap()

	var models []model.Model
	for m, err := range comps.Models(nil) {
		if err != nil {
			t.Fatal(err)
		}
		models = append(models, m)
	}
	if len(models) != 2 || models[0].ID != "prod-chat" || models[1].Name != "mini" || !slices.Equal(models[0].Media, media) {
		t.Fatalf("the deployments must be the models, got %+v", models)
	}

	res, err := comps.Complete(context.Background(), nil, hello("prod-chat"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Message.Content[0].(completion.Text).Text != "hello" {
		t.Fatalf("unexpected result %+v", res)
	}

	f, err := p.Files().Unwrap().Put(nil, file.CreateOptions{Name: "offer.pdf", MimeType: file.PDF, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("%PDF")), nil
	}})
	if err != nil || f.ID != "assistant-file-1" {
		t.Fatalf("unexpected upload %+v %v", f, err)
	}

	mutex.Lock()
	defer mutex.Unlock()
	body := bodies[0]
	if body["model"] != "prod-chat" || body["store"] != false || body["reasoning"] == nil || body["temperature"] != nil {
		t.Fatalf("the deployment must be asked statelessly, as a reasoning model, got %v", body)
	}
}

// A deployment, which does not reason, gets the request again without the reasoning, and with the temperature.
func TestDeploymentWithoutReasoning(t *testing.T) {
	var mutex sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mutex.Lock()
		bodies = append(bodies, body)
		mutex.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if body["reasoning"] != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"Unsupported parameter: 'reasoning.summary' is not supported with this model.","type":"invalid_request_error","param":"reasoning.summary","code":"unsupported_parameter"}}`)
			return
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)

	p := NewProvider("azure", Settings{Endpoint: srv.URL, APIKey: "k", Deployments: "gpt4o"})
	if _, err := p.Completions().Unwrap().Complete(context.Background(), nil, hello("gpt4o")); err != nil {
		t.Fatal(err)
	}

	mutex.Lock()
	defer mutex.Unlock()
	if len(bodies) != 2 || bodies[1]["temperature"] != 0.3 {
		t.Fatalf("the second request must go without reasoning and with the temperature, got %v", bodies)
	}
}

// The service principal gets a token with the client credentials flow, which is kept, renewed once the service
// refuses it, and sent as Bearer token.
func TestProviderWithServicePrincipal(t *testing.T) {
	var mutex sync.Mutex
	issued := 0
	refused := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/tenant-1/oauth2/v2.0/token":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.PostForm.Get("grant_type") != "client_credentials" || r.PostForm.Get("client_id") != "client-1" || r.PostForm.Get("client_secret") != "secret-1" || r.PostForm.Get("scope") != DefaultScope {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"AADSTS7000215: Invalid client secret provided."}`)
				return
			}
			issued++
			_, _ = io.WriteString(w, `{"token_type":"Bearer","expires_in":3599,"access_token":"token-`+string(rune('0'+issued))+`"}`)
		case "/openai/v1/responses":
			if r.Header.Get("api-key") != "" {
				t.Error("the service principal must not send an api key")
			}
			if r.Header.Get("Authorization") == "Bearer token-1" && !refused {
				// the first token is revoked after its first use
				refused = true
				_, _ = io.Copy(io.Discard, r.Body)
				_, _ = io.WriteString(w, answer)
				return
			}
			if r.Header.Get("Authorization") != "Bearer token-2" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":{"code":"401","message":"Access denied due to invalid subscription key or wrong API endpoint."}}`)
				return
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["model"] != "prod" {
				t.Errorf("the repeated request must carry its body, got %v (%v)", body, err)
			}
			_, _ = io.WriteString(w, answer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	old := authority
	authority = srv.URL
	t.Cleanup(func() { authority = old })

	p := NewProvider("azure", Settings{Endpoint: srv.URL, TenantID: "tenant-1", ClientID: "client-1", ClientSecret: "secret-1", Deployments: "prod"})
	comps := p.Completions().Unwrap()
	for range 2 {
		if _, err := comps.Complete(context.Background(), nil, hello("prod")); err != nil {
			t.Fatal(err)
		}
	}

	mutex.Lock()
	n := issued
	mutex.Unlock()
	if n != 2 {
		t.Fatalf("expected a token for the first request and a renewed one after the refusal, got %d", n)
	}

	// a wrong secret tells the reason of Entra ID
	bad := NewProvider("azure", Settings{Endpoint: srv.URL, TenantID: "tenant-1", ClientID: "client-1", ClientSecret: "wrong", Deployments: "prod"})
	_, err := bad.Completions().Unwrap().Complete(context.Background(), nil, hello("prod"))
	if err == nil || !strings.Contains(err.Error(), "AADSTS7000215") || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("the error must tell the reason without the secret, got %v", err)
	}
}

// Without an endpoint, or without a complete service principal, every call fails, instead of sending anything to
// OpenAI.
func TestIncompleteSettings(t *testing.T) {
	_, err := NewProvider("azure", Settings{APIKey: "k", Deployments: "prod"}).Completions().Unwrap().Complete(context.Background(), nil, hello("prod"))
	if err == nil || !strings.Contains(err.Error(), "endpoint") {
		t.Fatalf("expected the missing endpoint, got %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("no request must reach the service, got %s", r.URL.Path)
	}))
	t.Cleanup(srv.Close)

	_, err = NewProvider("azure", Settings{Endpoint: srv.URL, ClientID: "client-1", Deployments: "prod"}).Completions().Unwrap().Complete(context.Background(), nil, hello("prod"))
	if !errors.Is(err, errNoServicePrincipal) {
		t.Fatalf("expected the incomplete service principal, got %v", err)
	}
}
