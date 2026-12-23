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
	"iter"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider/echo"
	"go.wdy.de/nago/application/ai/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
)

// The application takes over a workbook, which nago cannot send, even with a provider without a Files
// capability, and the notice next to the upload button tells the user where attachments go.
func TestChat_OnAttachAndUploadHint(t *testing.T) {
	var mutex sync.Mutex
	var sent []completion.Message
	comps := &chatFake{parent: func(_ context.Context, opts completion.Options) (completion.Result, error) {
		mutex.Lock()
		sent = opts.Messages
		mutex.Unlock()
		return text("ok"), nil
	}}

	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.uicompletion.attachtest")
		cfg.RootView("chat", func(wnd core.Window) core.View {
			return uicompletion.Chat(wnd, uicompletion.ChatOptions{
				Sessions:           session.UseCases{},
				Completions:        comps,
				Provider:           echo.New("p", "p"),
				DisableCurrentTime: true,
				FileUpload:         true,
				UploadHint:         "Anhänge gehen an den KI-Anbieter.",
				OnAttach: func(_ auth.Subject, att uicompletion.Attachment) ([]completion.Content, bool, error) {
					if !strings.HasSuffix(att.Name, ".xlsx") {
						return nil, false, nil
					}
					return []completion.Content{completion.Text{Text: "Mappe " + att.Name + " abgelegt"}}, true, nil
				},
			})
		})
	})

	w := app.Open(t, user.SU(), "chat")
	w.Find(nagotest.Text("Anhänge gehen an den KI-Anbieter.")).Exactly(1)
	w.Click(w.Find(nagotest.Text("Datei")))
	imports := w.Imports()
	if len(imports) == 0 {
		t.Fatal("the upload button must request a file import")
	}

	w.Upload(string(imports[len(imports)-1].ID), nagotest.File("inventur.xlsx", []byte{0x50, 0x4b, 0x03, 0x04}))
	w.Type(w.Find(nagotest.Label("Nachricht")), "Bitte einlesen")
	w.Click(w.Find(nagotest.Text("Senden")))
	w.WaitFor(richText("ok"), 5*time.Second)

	mutex.Lock()
	defer mutex.Unlock()
	last := completion.FinalAnswer([]completion.Message{{Role: completion.Assistant, Content: sent[len(sent)-1].Content}})
	if !strings.Contains(last, "Mappe inventur.xlsx abgelegt") || !strings.Contains(last, "Bitte einlesen") {
		t.Fatalf("expected the content of the application in the user turn, got %q", last)
	}
}

// slowModels lists its models not before the gate is closed, like a provider, which answers slowly.
type slowModels struct {
	*chatFake
	gate chan struct{}
}

func (s slowModels) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	<-s.gate
	return s.chatFake.Models(subject)
}

// slowUploadChat opens a chat, which checks the picked files not before the gate is closed. Messages returns what the
// model got.
func slowUploadChat(t *testing.T) (w *nagotest.Window, remote *keepingFiles, gate chan struct{}, messages func() []completion.Message) {
	t.Helper()

	var mutex sync.Mutex
	var sent []completion.Message
	gate = make(chan struct{})
	comps := slowModels{gate: gate, chatFake: &chatFake{parent: func(_ context.Context, opts completion.Options) (completion.Result, error) {
		mutex.Lock()
		defer mutex.Unlock()
		sent = opts.Messages
		return text("ok"), nil
	}}}

	remote = &keepingFiles{files: map[file.ID][]byte{}}
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.uicompletion.slowuploadtest")
		cfg.RootView("chat", func(wnd core.Window) core.View {
			return ui.VStack(
				uicompletion.Chat(wnd, uicompletion.ChatOptions{
					Sessions:    session.UseCases{},
					Completions: comps,
					Provider:    keepingProvider{Provider: echo.New("p", "p"), files: remote},
					// with a model of its own, the agent needs the list of the models only for the files
					Agents:             []uicompletion.Agent{{ID: "fake", Name: "Fake", Model: "fake"}},
					DisableCurrentTime: true,
					FileUpload:         true,
				}),
				alert.BannerMessages(wnd),
			)
		})
	})

	return app.Open(t, user.SU(), "chat"), remote, gate, func() []completion.Message {
		mutex.Lock()
		defer mutex.Unlock()
		return sent
	}
}

func pick(w *nagotest.Window, name string, buf []byte) {
	w.Click(w.Find(nagotest.Text("Datei")))
	imports := w.Imports()
	w.Upload(string(imports[len(imports)-1].ID), nagotest.File(name, buf))
}

// The check of a picked file may take a while, because it asks the provider for its models. A message, which the user
// sends meanwhile, takes the file along.
func TestChat_SendDuringTheCheckTakesTheFileAlong(t *testing.T) {
	w, remote, gate, messages := slowUploadChat(t)

	pick(w, "logo.png", []byte("\x89PNG\r\n\x1a\nnot really a png"))
	w.Find(nagotest.TextContains("logo.png (")).Exactly(1)
	w.Type(w.Find(nagotest.Label("Nachricht")), "Was siehst du?")
	w.Click(w.Find(nagotest.Text("Senden")))
	close(gate)
	w.WaitFor(richText("ok"), 5*time.Second)

	if n := remote.count(); n != 1 {
		t.Fatalf("the provider must get the image, got %d files", n)
	}

	sent := messages()
	if _, ok := sent[len(sent)-1].Content[0].(completion.Media); !ok {
		t.Fatalf("the model must get the image, got %v", sent)
	}
}

// A file, which the model cannot read, is taken back by the check with the reason, and the other files stay.
func TestChat_CheckTakesBackAnUnreadableFile(t *testing.T) {
	w, _, gate, _ := slowUploadChat(t)

	pick(w, "logo.png", []byte("\x89PNG\r\n\x1a\nnot really a png"))
	pick(w, "offer.docx", []byte{0x50, 0x4b, 0x03, 0x04, 0x00})
	close(gate)

	w.WaitFor(nagotest.TextContains("Das gewählte Modell liest als Anhang nur"), 5*time.Second)
	w.FindAll(nagotest.TextContains("offer.docx (")).None()
	w.Find(nagotest.TextContains("logo.png (")).Exactly(1)
}

// A file, which the model cannot read, never reaches it, also if the user sends the message during the check: the send
// fails with the reason, and the message returns into the input.
func TestChat_SendDuringTheCheckRefusesAnUnreadableFile(t *testing.T) {
	w, remote, gate, messages := slowUploadChat(t)

	pick(w, "offer.docx", []byte{0x50, 0x4b, 0x03, 0x04, 0x00})
	w.Type(w.Find(nagotest.Label("Nachricht")), "Fasse zusammen")
	w.Click(w.Find(nagotest.Text("Senden")))
	close(gate)

	w.WaitFor(nagotest.TextContains("Das gewählte Modell liest als Anhang nur"), 5*time.Second)
	w.WaitFor(nagotest.Where("the message in the input", func(n nagotest.Node) bool {
		tf, ok := n.Component.(*proto.TextField)
		return ok && tf.Label == "Nachricht" && tf.Value == "Fasse zusammen"
	}), 5*time.Second)

	if n, sent := remote.count(), messages(); n != 0 || sent != nil {
		t.Fatalf("the file must not be sent, got %d files and %v", n, sent)
	}
}

// dropArea returns the id, with which the browser announces the files, which the user drops onto the chat.
func dropArea(t *testing.T, w *nagotest.Window) string {
	t.Helper()

	area := w.Find(nagotest.Where("the drop area", func(n nagotest.Node) bool {
		_, ok := n.Component.(*proto.FileDropArea)
		return ok
	})).Node().Component.(*proto.FileDropArea)
	if area.ScopeID == "" {
		t.Fatal("the drop area is disabled")
	}

	return string(area.Id)
}

// A dropped file is visible at once, but a message is not sent before its content has arrived, otherwise the model
// would answer without it.
func TestChat_DroppedFileBelongsToTheNextMessage(t *testing.T) {
	w, remote, gate, messages := slowUploadChat(t)
	close(gate)

	png := append([]byte("\x89PNG\r\n\x1a\nnot really a png"), make([]byte, 20<<20)...)
	u := w.Pick(dropArea(t, w), nagotest.DesktopFile{Path: "logo.png", Content: png}, nagotest.DesktopFile{Path: "notes.txt", Content: []byte("hello")})
	w.WaitFor(nagotest.Text("logo.png wird übertragen …"), 5*time.Second)
	w.Find(nagotest.Text("notes.txt wird übertragen …")).Exactly(1)

	w.Type(w.Find(nagotest.Label("Nachricht")), "Was siehst du?")
	if !slices.ContainsFunc(w.Find(nagotest.Text("Senden")).Node().Parents, func(parent proto.Component) bool {
		button, ok := parent.(*proto.Stack)
		return ok && bool(button.Disabled)
	}) {
		t.Fatal("the button must be disabled")
	}
	w.PressEnter(w.Find(nagotest.Label("Nachricht")))
	if sent := messages(); sent != nil {
		t.Fatalf("the message must wait for the file, got %v", sent)
	}

	// the second one overtakes the first one, whose connection gets lost, but the order stays
	u.LosePart(0, 5000)
	u.SendPart(1)
	u.Send()
	w.Click(w.Find(nagotest.Text("Senden")))
	w.WaitFor(richText("ok"), 5*time.Second)

	content := messages()[0].Content
	if media, ok := content[0].(completion.Media); !ok || media.Name != "logo.png" || len(content) != 3 {
		t.Fatalf("the model must get the image first, got %v", content)
	}

	remote.mutex.Lock()
	defer remote.mutex.Unlock()
	for _, got := range remote.files {
		if !bytes.Equal(got, png) {
			t.Fatalf("the provider must get the whole image, got %d bytes", len(got))
		}
	}
}

// A canceled file does not block the next message.
func TestChat_CanceledFileIsTakenBack(t *testing.T) {
	w, _, gate, messages := slowUploadChat(t)
	close(gate)

	u := w.Pick(dropArea(t, w), nagotest.DesktopFile{Path: "logo.png", Size: 20 << 20}, nagotest.DesktopFile{Path: "photo.png", Size: 20 << 20})
	u.SendPart(0)
	w.WaitFor(nagotest.Text("photo.png wird übertragen …"), 5*time.Second)
	u.Cancel()
	for deadline := time.Now().Add(5 * time.Second); w.FindAll(nagotest.TextContains("wird übertragen")).Len() > 0; w.Settle() {
		if time.Now().After(deadline) {
			t.Fatal("the canceled files are still staged")
		}
	}

	w.Type(w.Find(nagotest.Label("Nachricht")), "Hallo")
	w.Click(w.Find(nagotest.Text("Senden")))
	w.WaitFor(richText("ok"), 5*time.Second)
	if content := messages()[0].Content; len(content) != 1 {
		t.Fatalf("the model must only get the text, got %v", content)
	}
}
