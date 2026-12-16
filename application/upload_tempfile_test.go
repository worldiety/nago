// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// uploadTempFiles lists the files, into which Go writes what an upload does not keep in memory.
func uploadTempFiles(t *testing.T, dir string) []string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(dir, "multipart-*"))
	if err != nil {
		t.Fatal(err)
	}

	return files
}

// A large upload is written into a temporary file, which must not outlive its import. The server of Go removes it only,
// if nobody has copied the request, but the router and the logger of an application do, so this needs the real server.
func TestUploadLeavesNoTempFile(t *testing.T) {
	tmp := t.TempDir()
	for _, env := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(env, tmp)
	}

	const importID = "large-import"
	type result struct{ bytes, tempFiles int }
	received := make(chan result, 1)

	s := serveLinks(t, func(cfg *application.Configurator) {
		cfg.RootView(".", func(wnd core.Window) core.View {
			return ui.PrimaryButton(func() {
				wnd.ImportFiles(core.ImportFilesOptions{ID: importID, OnCompletion: func(files []core.File) {
					var size int64
					for _, file := range files {
						n, err := file.Transfer(&strings.Builder{})
						if err != nil {
							t.Error(err)
						}

						size += n
					}

					received <- result{bytes: int(size), tempFiles: len(uploadTempFiles(t, tmp))}
				}})
			}).Title("import")
		})
	})
	loginOwners(s)

	w := nagotest.Dial(t, s.base, ".", nagotest.Session(string(sidP)))
	w.Click(w.Find(nagotest.Text("import")))

	content := strings.Repeat("x", 3<<20)
	if status, body := uploadAs(t, s.base, sidP, w.ScopeID(), importID, content); status != http.StatusOK {
		t.Fatalf("want 200, got %d with %q", status, body)
	}

	if got := <-received; got.bytes != len(content) || got.tempFiles != 1 {
		t.Fatalf("the import must read the entire upload from its temporary file, got %+v", got)
	}

	if files := uploadTempFiles(t, tmp); len(files) != 0 {
		t.Fatalf("the upload has left %v", files)
	}
}
