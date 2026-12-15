// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion_test

import (
	"context"
	"iter"
	"sync"
	"sync/atomic"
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

// countedModels counts how often the provider is asked for its models.
type countedModels struct {
	slowModels
	asked atomic.Int32
}

func (c *countedModels) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	c.asked.Add(1)
	return c.slowModels.Models(subject)
}

// modelChat is a chat, whose agent has no model, thus it asks the provider, which answers not before release.
type modelChat struct {
	*nagotest.Window
	comps    *countedModels
	remote   *keepingFiles
	sessions session.UseCases
	release  func()

	mutex sync.Mutex
	sent  []completion.Options
}

func (c *modelChat) requests() []completion.Options {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.sent
}

func openModelChat(t *testing.T) *modelChat {
	t.Helper()

	gate := make(chan struct{})
	c := &modelChat{
		remote:   &keepingFiles{files: map[file.ID][]byte{}},
		sessions: testSessions(t),
		release:  sync.OnceFunc(func() { close(gate) }),
	}
	c.comps = &countedModels{slowModels: slowModels{gate: gate, chatFake: &chatFake{parent: func(_ context.Context, opts completion.Options) (completion.Result, error) {
		c.mutex.Lock()
		defer c.mutex.Unlock()
		c.sent = append(c.sent, opts)
		return text("ok"), nil
	}}}}

	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.uicompletion.modeltest")
		cfg.RootView("chat", func(wnd core.Window) core.View {
			return ui.VStack(
				uicompletion.Chat(wnd, uicompletion.ChatOptions{
					Sessions:           c.sessions,
					History:            true,
					Completions:        c.comps,
					Provider:           keepingProvider{Provider: echo.New("p", "p"), files: c.remote},
					DisableCurrentTime: true,
					FileUpload:         true,
				}),
				alert.BannerMessages(wnd),
			)
		})
	})

	c.Window = app.Open(t, user.SU(), "chat")
	t.Cleanup(c.release)
	return c
}

// input matches the message field with the given draft.
func input(draft string) nagotest.Matcher {
	return nagotest.Where("the draft "+draft, func(n nagotest.Node) bool {
		tf, ok := n.Component.(*proto.TextField)
		return ok && tf.Label == "Nachricht" && string(tf.Value) == draft
	})
}

// Without a model of its own, the agent uses the first one of the provider. The provider may answer slowly, which must
// not freeze the window: the chat shows the message and works on it.
func TestChat_SendDoesNotWaitForTheModels(t *testing.T) {
	c := openModelChat(t)

	c.Type(c.Find(nagotest.Label("Nachricht")), "Hallo")
	c.Click(c.Find(nagotest.Text("Senden")))
	c.Find(richText("Hallo")).Exactly(1)
	c.Find(nagotest.Text("Stopp")).Exactly(1)
	if n := len(c.requests()); n != 0 {
		t.Fatalf("the model is not known yet, got %d requests", n)
	}

	c.release()
	c.WaitFor(richText("ok"), 5*time.Second)

	if sent := c.requests(); len(sent) != 1 || sent[0].Model != "fake" {
		t.Fatalf("expected one request to the first model of the provider, got %v", sent)
	}

	// the session is created without a model, and gets it from its first turn
	for s, err := range c.sessions.FindAll(user.SU(), session.FindAllOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if s.Model != "fake" {
			t.Fatalf("the session must know its model, got %q", s.Model)
		}
	}
	waitForSessions(t, c.sessions, 1)
}

// A stop does not wait for the provider either: the message returns into the input, nothing has been sent or uploaded,
// and no empty conversation stays.
func TestChat_StopDoesNotWaitForTheModels(t *testing.T) {
	c := openModelChat(t)

	pick(c.Window, "logo.png", []byte("\x89PNG\r\n\x1a\nnot really a png"))
	c.Type(c.Find(nagotest.Label("Nachricht")), "Hallo")
	c.Click(c.Find(nagotest.Text("Senden")))
	c.Click(c.Find(nagotest.Text("Stopp")))

	c.WaitFor(input("Hallo"), 5*time.Second)
	c.Find(nagotest.TextContains("Die KI wurde angehalten.")).Exactly(1)
	c.Find(nagotest.TextContains("logo.png (")).Exactly(1)
	c.Find(nagotest.Text("Senden")).Exactly(1)
	waitForSessions(t, c.sessions, 0)

	c.release()
	c.Settle()
	if files, sent := c.remote.count(), c.requests(); files != 0 || len(sent) != 0 {
		t.Fatalf("a stopped message must not be sent, got %d files and %v", files, sent)
	}

	// and the next try works
	c.Click(c.Find(nagotest.Text("Senden")))
	c.WaitFor(richText("ok"), 5*time.Second)
	if n := c.remote.count(); n != 1 {
		t.Fatalf("the message must take its file along, got %d files", n)
	}
}

// The models tell both, the default model and the files it reads, thus a message asks the provider once.
func TestChat_SendAsksForTheModelsOnce(t *testing.T) {
	c := openModelChat(t)
	c.release()

	pick(c.Window, "logo.png", []byte("\x89PNG\r\n\x1a\nnot really a png"))
	c.Type(c.Find(nagotest.Label("Nachricht")), "Was siehst du?")
	deadline := time.Now().Add(5 * time.Second)
	for c.comps.asked.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	picked := c.comps.asked.Load()

	c.Click(c.Find(nagotest.Text("Senden")))
	c.WaitFor(richText("ok"), 5*time.Second)
	if n := c.comps.asked.Load() - picked; n != 1 {
		t.Fatalf("expected the send to ask for the models once, got %d times", n)
	}
	if n := c.remote.count(); n != 1 {
		t.Fatalf("the provider must get the image, got %d files", n)
	}
}
