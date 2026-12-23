// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"io"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

func TestFileDropArea(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.ui.filedropareatest")
		cfg.RootView("drop", func(wnd core.Window) core.View {
			disabled := core.AutoState[bool](wnd)
			received := core.AutoState[string](wnd)

			return ui.VStack(
				ui.PrimaryButton(func() { disabled.Set(!disabled.Get()) }).Title("toggle"),
				ui.FileDropArea(ui.Text("received: "+received.Get()), core.ImportFilesOptions{
					ID:               "files",
					Multiple:         true,
					MaxBytes:         100,
					AllowedMimeTypes: []string{"text/plain"},
					OnCompletion: func(files []core.File) {
						for _, file := range files {
							r, err := file.Open()
							if err != nil {
								t.Error(err)
								return
							}
							defer r.Close()

							buf, _ := io.ReadAll(r)
							received.Set(received.Get() + file.Name() + "=" + string(buf) + ";")
						}
					},
				}).Label("drop it").Disabled(disabled.Get()).Frame(ui.Frame{}.FullWidth()),
			)
		})
	})

	w := app.Open(t, user.SU(), "drop")
	area := func() *proto.FileDropArea {
		return w.Find(nagotest.Type[*proto.FileDropArea]()).Node().Component.(*proto.FileDropArea)
	}

	got := area()
	if got.Id != "files" || got.ScopeID != proto.Str(w.ScopeID()) || !got.Multiple || got.Directories || got.MaxBytes != 100 ||
		len(got.AllowedMimeTypes) != 1 || got.Label != "drop it" || got.Frame.Width != "100%" {
		t.Fatalf("unexpected area: %+v", got)
	}

	w.Pick("files",
		nagotest.DesktopFile{Path: "a.txt", Content: []byte("hello")},
		nagotest.DesktopFile{Path: "b.txt", Content: []byte("world")},
	).Send()
	w.Find(nagotest.Text("received: a.txt=hello;b.txt=world;"))

	w.Click(w.Find(nagotest.Text("toggle")))
	if got := area(); got.ScopeID != "" {
		t.Fatalf("a disabled area must not know, where to send the files: %+v", got)
	}
}
