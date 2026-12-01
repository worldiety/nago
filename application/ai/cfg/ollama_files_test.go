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
	"go.wdy.de/nago/application/ai/provider/ollama"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
)

// An Ollama provider has no files API, yet the AI management gives it files: the chat uploads an image, and the
// request carries the image inline. A vision model declares the images it reads.
func TestOllamaGetsFilesKeptByNago(t *testing.T) {
	var mutex sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"llava","object":"model"}]}`))
		case "/api/show":
			_, _ = w.Write([]byte(`{"capabilities":["completion","vision"]}`))
		case "/v1/chat/completions":
			buf, _ := io.ReadAll(r.Body)
			mutex.Lock()
			bodies = append(bodies, string(buf))
			mutex.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "1", "object": "chat.completion", "model": "llava",
				"choices": []any{map[string]any{"index": 0, "finish_reason": "stop",
					"message": map[string]any{"role": "assistant", "content": "a logo"}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	var mgmt Management
	var cfg *application.Configurator
	nagotest.New(t, func(c *application.Configurator) {
		c.SetApplicationID("de.worldiety.ollamafilestest")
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

	id, err := secrets.UseCases.CreateSecret(user.SU(), ollama.Settings{Name: "Ollama", BaseURL: srv.URL + "/v1"})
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

	if prov.Files().IsNone() {
		t.Fatal("the Ollama provider must get files kept by nago")
	}

	comps := prov.Completions().Unwrap()
	if media := completion.MediaOf(user.SU(), comps, "llava"); !slices.Equal(media, []file.Type{file.PNG, file.JPEG}) {
		t.Fatalf("a vision model must declare PNG and JPEG, got %v", media)
	}

	uploaded, err := prov.Files().Unwrap().Put(user.SU(), file.CreateOptions{Name: "logo.png", MimeType: file.PNG, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("png")), nil
	}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = comps.Complete(context.Background(), user.SU(), completion.Options{Model: "llava", Messages: []completion.Message{{Role: completion.User, Content: []completion.Content{
		completion.Text{Text: "what is this?"},
		completion.Media{MimeType: file.PNG, Name: "logo.png", Source: completion.Source{FileID: option.Some(uploaded.ID), Provider: string(prov.Identity())}},
	}}}})
	if err != nil {
		t.Fatal(err)
	}

	mutex.Lock()
	defer mutex.Unlock()
	if len(bodies) != 1 || !strings.Contains(bodies[0], "data:image/png;base64,cG5n") {
		t.Fatalf("the request must carry the image inline, got %v", bodies)
	}
}
