// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package hapi

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"go.wdy.de/nago/pkg/oas/v31"
)

// The files of a form are readable until the response is written, and their temporary files are gone after it. The
// request of the handler is a copy, like behind the router of an application, so the server of Go does not remove them.
func TestFilesFromFormFieldLeavesNoTempFile(t *testing.T) {
	tmp := t.TempDir()
	for _, env := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(env, tmp)
	}

	tempFiles := func() int {
		files, err := filepath.Glob(filepath.Join(tmp, "multipart-*"))
		if err != nil {
			t.Fatal(err)
		}

		return len(files)
	}

	type upload struct{ files []*multipart.FileHeader }
	type answer struct{ Bytes, TempFiles int }

	mux := http.NewServeMux()
	api := NewAPI(&oas.OpenAPI{Paths: oas.Paths{}}, Options{RegisterHandler: func(method, pattern string, handler http.HandlerFunc) {
		mux.HandleFunc(method+" "+pattern, func(w http.ResponseWriter, r *http.Request) {
			handler(w, r.WithContext(context.WithValue(r.Context(), "copied", true)))
		})
	}})

	var got answer
	Post[upload](api, Operation{Path: "/files"}).
		Request(FilesFromFormField("files", func(dst *upload, files []*multipart.FileHeader) error {
			dst.files = files
			return nil
		})).
		Response(ToJSON[upload, answer](func(in upload) (answer, error) {
			for _, header := range in.files {
				f, err := header.Open()
				if err != nil {
					return answer{}, err
				}

				n, err := io.Copy(io.Discard, f)
				_ = f.Close()
				if err != nil {
					return answer{}, err
				}

				got.Bytes += int(n)
			}

			got.TempFiles = tempFiles()
			return got, nil
		}))

	srv := httptest.NewServer(mux)
	defer srv.Close()

	const size = 3 << 20
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("files", "a.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(make([]byte, size)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	resp, err := http.Post(srv.URL+"/files", form.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if want := (answer{Bytes: size, TempFiles: 1}); resp.StatusCode != http.StatusOK || got != want {
		t.Fatalf("want %+v, got %d with %+v", want, resp.StatusCode, got)
	}

	srv.Close() // waits for the handler
	if n := tempFiles(); n != 0 {
		t.Fatalf("the request has left %d temporary files", n)
	}
}
