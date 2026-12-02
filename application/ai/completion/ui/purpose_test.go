// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/provider/azureopenai"
	"go.wdy.de/nago/application/ai/provider/openai"
	"go.wdy.de/nago/application/user"
)

// Every way of a file to the provider leaves the purpose to the provider: Azure OpenAI uploads with assistants,
// because it does not know user_data, and OpenAI with user_data. Both speak to an imitated Files API.
func TestUploadsTakeThePurposeOfTheProvider(t *testing.T) {
	var mutex sync.Mutex
	var purposes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/files") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}

		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("unreadable upload: %v", err)
		}

		mutex.Lock()
		purposes = append(purposes, r.FormValue("purpose"))
		mutex.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"file-1","object":"file","bytes":4,"created_at":1700000000,"filename":"photo.png","purpose":"`+r.FormValue("purpose")+`"}`)
	}))
	t.Cleanup(srv.Close)

	png := []byte("\x89PNG")
	azure := azureopenai.NewProvider("azure", azureopenai.Settings{Endpoint: srv.URL, APIKey: "azure-key", Deployments: "prod-chat"})
	oai := openai.NewProvider("openai", openai.Settings{BaseURL: srv.URL + "/v1", Token: "openai-key"})

	ways := map[string]func(prov provider.Provider) error{
		// an attachment of the chat
		"attachment": func(prov provider.Provider) error {
			target := uploadTarget{files: prov.Files().Unwrap(), provider: prov.Identity(), accepted: []file.Type{file.PNG}}
			_, err := buildUploadContent(user.SU(), target, uploadOwner("session-1"), []stagedFile{{Name: "photo.png", Mime: file.PNG, Data: png}}, nil)
			return err
		},
		// a file of a tool, e.g. view_file, and every other user of the FileUploader
		"tool file": func(prov provider.Provider) error {
			_, err := ProviderFileUploaderFor(prov, "session-1")(user.SU(), completion.OpenedFile{Name: "photo.png", MimeType: file.PNG, Open: func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(png)), nil
			}})
			return err
		},
	}

	for _, row := range []struct {
		way  string
		prov provider.Provider
		want string
	}{
		{"attachment", azure, "assistants"},
		{"attachment", oai, "user_data"},
		{"tool file", azure, "assistants"},
		{"tool file", oai, "user_data"},
	} {
		mutex.Lock()
		purposes = nil
		mutex.Unlock()

		if err := ways[row.way](row.prov); err != nil {
			t.Fatalf("%s at %s: %v", row.way, row.prov.Identity(), err)
		}

		mutex.Lock()
		got := purposes
		mutex.Unlock()
		if len(got) != 1 || got[0] != row.want {
			t.Errorf("%s at %s: expected one upload with the purpose %q, got %q", row.way, row.prov.Identity(), row.want, got)
		}
	}
}
