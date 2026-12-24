// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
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

// folderApp shows the content of a folder, whose area and dialog have the same ID for each folder.
type folderApp struct {
	*nagotest.Window
	mutex    sync.Mutex
	received []string
}

func newFolderApp(t *testing.T) *folderApp {
	res := &folderApp{}
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.ui.filedropareafolder")
		cfg.RootView("folder", func(wnd core.Window) core.View {
			folder := core.AutoState[string](wnd).Init(func() string { return "A" })
			count := core.AutoState[int](wnd)
			current := folder.Get()
			options := core.ImportFilesOptions{
				ID:          "files",
				Multiple:    true,
				Directories: true,
				OnCompletion: func(files []core.File) {
					res.mutex.Lock()
					defer res.mutex.Unlock()

					for _, file := range files {
						res.received = append(res.received, fmt.Sprintf("%s: %s (%s)", current, core.PathOf(file), file.Name()))
					}
				},
			}

			return ui.VStack(
				ui.PrimaryButton(func() { folder.Set("B") }).Title("open B"),
				ui.PrimaryButton(func() { count.Set(count.Get() + 1) }).Title("render"),
				ui.PrimaryButton(func() { wnd.ImportFiles(options) }).Title("pick"),
				ui.FileDropArea(ui.Text(fmt.Sprintf("folder %s %d", current, count.Get())), options),
			)
		})
	})
	res.Window = app.Open(t, user.SU(), "folder")
	return res
}

func (a *folderApp) click(title string) {
	a.Click(a.Find(nagotest.Text(title)))
}

func (a *folderApp) expect(t *testing.T, want ...string) {
	t.Helper()

	a.mutex.Lock()
	defer a.mutex.Unlock()

	if !slices.Equal(a.received, want) {
		t.Fatalf("want %q, got %q", want, a.received)
	}
}

// The browser needs a while to walk through a dropped folder. Meanwhile, the user may already open another one.
func TestFileDropAreaReceivesWhatWasDroppedOntoIt(t *testing.T) {
	w := newFolderApp(t)
	dropped := w.NewUpload("files")
	w.click("open B")
	w.Find(nagotest.Text("folder B 0"))
	dropped.Add(nagotest.DesktopFile{Path: "holiday/beach.jpg", Content: []byte("x")})
	dropped.Send()
	w.expect(t, "A: holiday/beach.jpg (beach.jpg)")

	w.Pick("files", nagotest.DesktopFile{Path: "b.jpg", Content: []byte("x")}).Send()
	w.expect(t, "A: holiday/beach.jpg (beach.jpg)", "B: b.jpg (b.jpg)")
}

func TestFileDialogBelongsToItsOptions(t *testing.T) {
	w := newFolderApp(t)
	w.click("pick")
	picked := w.NewUpload("files")
	w.click("open B")
	for range 60 {
		w.click("render")
	}

	picked.Add(nagotest.DesktopFile{Path: "a.jpg", Content: []byte("x")})
	picked.Send()
	w.expect(t, "A: a.jpg (a.jpg)")
}

func TestFileDropAreaRefusesWhatItDoesNotKnowAnymore(t *testing.T) {
	w := newFolderApp(t)
	late, bound := w.NewUpload("files"), w.NewUpload("files")
	bound.Add()
	w.click("open B")
	for range 60 {
		w.click("render")
	}

	file := nagotest.DesktopFile{Path: "a.jpg", Content: []byte("x")}
	if status := late.TryAdd(file); status != http.StatusNotFound {
		t.Fatalf("unexpected status %d", status)
	}

	bound.Add(file)
	bound.Send()
	w.expect(t, "A: a.jpg (a.jpg)")
}
