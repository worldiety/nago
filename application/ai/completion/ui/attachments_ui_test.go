// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/localfiles"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/provider/echo"
	"go.wdy.de/nago/application/ai/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/blob/mem"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// keepingFiles are the files of a provider like Anthropic, which takes an upload, but never gives it back.
type keepingFiles struct {
	mutex sync.Mutex
	files map[file.ID][]byte
}

func (k *keepingFiles) All(auth.Subject) iter.Seq2[file.File, error] {
	return func(func(file.File, error) bool) {}
}

func (k *keepingFiles) FindByID(auth.Subject, file.ID) (option.Opt[file.File], error) {
	return option.None[file.File](), nil
}

func (k *keepingFiles) Delete(auth.Subject, file.ID) error { return nil }

func (k *keepingFiles) Put(_ auth.Subject, opts file.CreateOptions) (file.File, error) {
	r, err := opts.Open()
	if err != nil {
		return file.File{}, err
	}
	defer r.Close()
	buf, err := io.ReadAll(r)
	if err != nil {
		return file.File{}, err
	}

	k.mutex.Lock()
	defer k.mutex.Unlock()
	id := file.ID(fmt.Sprintf("file_%d", len(k.files)+1))
	k.files[id] = buf
	return file.File{ID: id, Name: opts.Name, MimeType: opts.MimeType}, nil
}

func (k *keepingFiles) Get(auth.Subject, file.ID) (option.Opt[io.ReadCloser], error) {
	return option.None[io.ReadCloser](), file.ErrNotDownloadable
}

func (k *keepingFiles) count() int {
	k.mutex.Lock()
	defer k.mutex.Unlock()
	return len(k.files)
}

// keepingProvider has the files of keepingFiles.
type keepingProvider struct {
	*echo.Provider
	files *keepingFiles
}

func (p keepingProvider) Files() option.Opt[provider.Files] {
	return option.Some[provider.Files](p.files)
}

// An attached image and an attached SVG appear in the bubble of the user as pictures, which are loaded through the
// copy nago keeps, although the provider never gives the image back. A click opens the preview with a download. A text
// file appears as a chip instead of its content, while the model reads the content.
func TestChat_ShowsAttachments(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nnot really a png")
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`)
	csv := []byte("a;b\n1;2\n")

	var mutex sync.Mutex
	var sent []completion.Message
	comps := &chatFake{parent: func(_ context.Context, opts completion.Options) (completion.Result, error) {
		mutex.Lock()
		sent = opts.Messages
		mutex.Unlock()
		return text("ok"), nil
	}}

	store := localfiles.New(json.NewSloppyJSONRepository[localfiles.Entry, file.ID](mem.NewBlobStore("entries")), mem.NewBlobStore("blobs"))
	remote := &keepingFiles{files: map[file.ID][]byte{}}
	prov, err := store.Decorate(keepingProvider{Provider: echo.New("p", "p"), files: remote})
	if err != nil {
		t.Fatal(err)
	}

	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.uicompletion.attachmentstest")
		cfg.RootView("chat", func(wnd core.Window) core.View {
			return uicompletion.Chat(wnd, uicompletion.ChatOptions{
				Sessions:           session.UseCases{},
				Completions:        comps,
				Provider:           prov,
				DisableCurrentTime: true,
				FileUpload:         true,
			})
		})
	})

	w := app.Open(t, user.SU(), "chat")
	w.Click(w.Find(nagotest.Text("Datei")))
	imports := w.Imports()
	w.Upload(string(imports[len(imports)-1].ID),
		nagotest.File("logo.png", png),
		nagotest.File("drawing.svg", svg),
		nagotest.File("numbers.csv", csv),
	)
	w.Type(w.Find(nagotest.Label("Nachricht")), "Was siehst du?")
	w.Click(w.Find(nagotest.Text("Senden")))
	w.WaitFor(richText("ok"), 5*time.Second)

	// the provider got the image, the model read the SVG and the CSV as text
	mutex.Lock()
	transcript := fmt.Sprintf("%v", sent)
	mutex.Unlock()
	if n := remote.count(); n != 1 {
		t.Fatalf("the provider must get the image only, got %d files", n)
	}
	if !strings.Contains(transcript, "a;b") || !strings.Contains(transcript, "<svg") {
		t.Fatalf("the model must read the text files, got %s", transcript)
	}

	// the copy of the image is shown, after the turn is stored with the id of the provider file
	w.WaitFor(image("logo.png"), 5*time.Second)
	assertShared(t, app, w.Find(image("logo.png")), "image/png", png)
	assertShared(t, app, w.Find(image("drawing.svg")), "image/svg+xml", svg)

	// the CSV is a chip, its content is not part of the bubble
	w.Find(nagotest.Text("numbers.csv")).Exactly(1)
	w.FindAll(richText("a;b")).None()

	w.Click(w.Find(opener("logo.png")))
	w.Click(w.Find(nagotest.Where("download button", func(n nagotest.Node) bool {
		tv, ok := n.Component.(*proto.TextView)
		return ok && (tv.Value == "Herunterladen" || tv.Value == "Download")
	})))

	downloads := w.Downloads()
	if len(downloads) == 0 || len(downloads[len(downloads)-1].Files) != 1 {
		t.Fatalf("the preview must offer the download, got %v", downloads)
	}
	got := downloads[len(downloads)-1].Files[0]
	var buf bytes.Buffer
	if _, err := got.Transfer(&buf); err != nil || got.Name() != "logo.png" || !bytes.Equal(buf.Bytes(), png) {
		t.Fatalf("the download must deliver the image, got %q %q %v", got.Name(), buf.String(), err)
	}
}

// image matches the picture of a file in the chat.
func image(name string) nagotest.Matcher {
	return nagotest.Where("Image("+name+")", func(n nagotest.Node) bool {
		img, ok := n.Component.(*proto.Img)
		return ok && string(img.AccessibilityLabel) == name && img.Uri != ""
	})
}

// opener matches what opens the preview of a file.
func opener(name string) nagotest.Matcher {
	return nagotest.Where("Opener("+name+")", func(n nagotest.Node) bool {
		s, ok := n.Component.(*proto.Stack)
		return ok && s.Action != 0 && strings.Contains(string(s.AccessibilityLabel), name)
	})
}

// assertShared checks, that the picture loads the content with its media type through the link of the window.
func assertShared(t *testing.T, app *nagotest.App, sel nagotest.Selection, mediaType string, want []byte) {
	t.Helper()

	img := sel.Node().Component.(*proto.Img)
	r, err := app.Shared(core.URI(img.Uri))
	if err != nil {
		t.Fatal(err)
	}
	if closer, ok := r.(io.Closer); ok {
		defer closer.Close()
	}

	if mt, ok := r.(core.ReaderWithMimeType); !ok || mt.MimeType() != mediaType {
		t.Fatalf("the link must tell the media type %s", mediaType)
	}

	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the link must deliver the content, got %q, %v", got, err)
	}
}
