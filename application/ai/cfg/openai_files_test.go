// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/provider/openai"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
)

// The OpenAI provider keeps its files at OpenAI: the AI management does not keep them itself, the upload goes to the
// Files API and the request references the file by its id. A model with vision declares the documents it reads.
func TestOpenAIKeepsFilesAtOpenAI(t *testing.T) {
	var mutex sync.Mutex
	var bodies []string
	uploads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"gpt-5.1","object":"model"}]}`))
		case "/v1/files":
			mutex.Lock()
			uploads++
			mutex.Unlock()
			_, _ = w.Write([]byte(`{"id":"file-abc","object":"file","bytes":4,"created_at":1700000000,"filename":"offer.pdf","purpose":"user_data"}`))
		case "/v1/responses":
			buf, _ := io.ReadAll(r.Body)
			mutex.Lock()
			bodies = append(bodies, string(buf))
			mutex.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "resp_1", "status": "completed", "model": "gpt-5.1",
				"output": []any{map[string]any{"type": "message", "role": "assistant", "content": []any{
					map[string]any{"type": "output_text", "text": "an offer", "annotations": []any{}},
				}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	var mgmt Management
	var cfg *application.Configurator
	nagotest.New(t, func(c *application.Configurator) {
		c.SetApplicationID("de.worldiety.openaifilestest")
		cfg = c
		var err error
		mgmt, err = Enable(c)
		if err != nil {
			t.Fatal(err)
		}
	})

	secrets, err := cfg.SecretManagement()
	if err != nil {
		t.Fatal(err)
	}

	id, err := secrets.UseCases.CreateSecret(user.SU(), openai.Settings{Name: "OpenAI", Token: "sk-test", BaseURL: srv.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := secrets.UseCases.UpdateMySecretGroups(user.SU(), id, []group.ID{group.System}); err != nil {
		t.Fatal(err)
	}

	var prov provider.Provider
	deadline := time.Now().Add(10 * time.Second)
	for prov == nil {
		if time.Now().After(deadline) {
			t.Fatal("the provider was not loaded")
		}
		time.Sleep(10 * time.Millisecond)
		if opt, _ := mgmt.UseCases.FindProviderByID(user.SU(), provider.ID(id)); opt.IsSome() {
			prov = opt.Unwrap()
		}
	}

	comps := prov.Completions().Unwrap()
	if media := completion.MediaOf(user.SU(), comps, "gpt-5.1"); !slices.Contains(media, file.PDF) || !slices.Contains(media, file.DOCX) {
		t.Fatalf("a model with vision must declare documents, got %v", media)
	}

	uploaded, err := prov.Files().Unwrap().Put(user.SU(), file.CreateOptions{Name: "offer.pdf", MimeType: file.PDF, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("%PDF")), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if uploaded.ID != "file-abc" {
		t.Fatalf("the file must be uploaded to OpenAI, got %+v", uploaded)
	}

	_, err = comps.Complete(context.Background(), user.SU(), completion.Options{Model: "gpt-5.1", Messages: []completion.Message{{Role: completion.User, Content: []completion.Content{
		completion.Text{Text: "what is this?"},
		completion.Media{MimeType: file.PDF, Name: "offer.pdf", Source: completion.Source{FileID: option.Some(uploaded.ID), Provider: string(prov.Identity())}},
	}}}})
	if err != nil {
		t.Fatal(err)
	}

	mutex.Lock()
	defer mutex.Unlock()
	if uploads != 1 || len(bodies) != 1 || !strings.Contains(bodies[0], `{"type":"input_file","file_id":"file-abc"}`) || !strings.Contains(bodies[0], `"store":false`) {
		t.Fatalf("the request must reference the uploaded file, got %d uploads and %v", uploads, bodies)
	}
}
