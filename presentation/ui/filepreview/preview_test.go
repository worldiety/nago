// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package filepreview_test

import (
	"io"
	"strings"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/filepreview"
)

// maxText is the size of the largest text, which the preview shows.
const maxText = 2 * 1024 * 1024

// The preview shows a text of up to 2 MiB entirely. A larger one is not cut silently, instead the notice offers the
// download, which delivers the entire file.
func TestOverlayTextLimit(t *testing.T) {
	const notice = "Für diese Datei kann keine Vorschau angezeigt werden. Laden Sie die Datei herunter, um sie in einer passenden Anwendung anzuzeigen."

	line := strings.Repeat("a", 1023) + "\n"
	full := strings.Repeat(line, maxText/len(line))
	if len(full) != maxText {
		t.Fatalf("the text has %d bytes, want %d", len(full), maxText)
	}

	tests := []struct {
		name string
		file string
		text string
		// shown tells that the preview shows the text, otherwise the notice
		shown bool
	}{
		{name: "a small text", file: "a.txt", text: "hello", shown: true},
		{name: "text of 2 MiB", file: "a.txt", text: full, shown: true},
		{name: "text of 2 MiB and one byte", file: "a.txt", text: full + "b"},
		{name: "a character across the limit", file: "a.txt", text: full[:maxText-1] + "ä"},
		{name: "a character up to the limit", file: "a.txt", text: full[:maxText-2] + "ä", shown: true},
		{name: "a small markdown", file: "a.md", text: "hello", shown: true},
		{name: "markdown of 2 MiB and one byte", file: "a.md", text: full + "b"},
		{name: "a file, which is no text", file: "a.docx", text: "hello"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := nagotest.New(t, func(cfg *application.Configurator) {
				cfg.RootView(".", func(wnd core.Window) core.View {
					presented := core.AutoState[bool](wnd)
					return ui.VStack(
						ui.PrimaryButton(func() { presented.Set(true) }).Title("open"),
						filepreview.Overlay(wnd, presented, filepreview.File{
							ID:   "file",
							Name: tt.file,
							Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(tt.text)), nil },
						}),
					)
				})
			})

			w := app.Open(t, nil, ".")
			w.FindAll(nagotest.Label("Vorschau schließen")).None()
			w.Click(w.Find(nagotest.Text("open")))
			w.Find(nagotest.Label("Vorschau schließen"))

			editors := w.FindAll(nagotest.Type[*proto.CodeEditor]())
			downloads := w.FindAll(nagotest.Text("Herunterladen"))
			if !tt.shown {
				editors.None()
				w.Find(nagotest.Text(notice))
				downloads.Exactly(2) // the one of the header and the prominent one of the notice
				w.Click(downloads.At(1))
				if got := exported(t, w); got != tt.text {
					t.Errorf("the download has %d bytes, want %d", len(got), len(tt.text))
				}

				return
			}

			w.FindAll(nagotest.Text(notice)).None()
			downloads.Exactly(1)
			if strings.HasSuffix(tt.file, ".md") {
				editors.None()
				w.FindAll(nagotest.Where("markdown", func(n nagotest.Node) bool {
					rt, ok := n.Component.(*proto.RichText)
					return ok && strings.Contains(string(rt.Value), tt.text)
				})).Exactly(1)
				return
			}

			editor := editors.Exactly(1).Node().Component.(*proto.CodeEditor)
			if string(editor.Value) != tt.text {
				t.Errorf("the preview shows %d bytes, want %d", len(editor.Value), len(tt.text))
			}
		})
	}
}

// exported returns the content of the single file, which the window has exported.
func exported(t *testing.T, w *nagotest.Window) string {
	t.Helper()

	downloads := w.Downloads()
	if len(downloads) != 1 || len(downloads[0].Files) != 1 {
		t.Fatalf("want a single download, got %v", downloads)
	}

	var sb strings.Builder
	if _, err := downloads[0].Files[0].Transfer(&sb); err != nil {
		t.Fatal(err)
	}

	return sb.String()
}
