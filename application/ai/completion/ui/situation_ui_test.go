// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion_test

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider/echo"
	"go.wdy.de/nago/application/ai/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
)

// situationFake records the messages of every request of the conversation and answers them with their number.
type situationFake struct {
	mutex sync.Mutex
	seen  [][]completion.Message
}

func (f *situationFake) Models(auth.Subject) iter.Seq2[model.Model, error] {
	return func(yield func(model.Model, error) bool) { yield(model.Model{ID: "fake"}, nil) }
}

func (f *situationFake) Complete(_ context.Context, _ auth.Subject, opts completion.Options) (completion.Result, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if opts.MaxTokens == 64 {
		// the title of the conversation
		return text("Titel"), nil
	}
	f.seen = append(f.seen, opts.Messages)
	return text(fmt.Sprintf("Antwort %d", len(f.seen))), nil
}

func (f *situationFake) Stream(context.Context, auth.Subject, completion.Options) iter.Seq2[completion.Delta, error] {
	return nil
}

// The chat gives the model the page of the user before a message, when the page changed since the model read it
// last, and the user does not see it; with and without a persisted history.
func TestChat_SituationGoesWithTheMessages(t *testing.T) {
	for _, history := range []bool{false, true} {
		fake := &situationFake{}
		var sessions session.UseCases
		if history {
			sessions = testSessions(t)
		}

		var mutex sync.Mutex
		page := "Route: /a"
		setPage := func(p string) {
			mutex.Lock()
			defer mutex.Unlock()
			page = p
		}

		app := nagotest.New(t, func(cfg *application.Configurator) {
			cfg.SetApplicationID("de.worldiety.uicompletion.test")
			cfg.RootView("chat", func(wnd core.Window) core.View {
				return uicompletion.Chat(wnd, uicompletion.ChatOptions{
					Sessions:           sessions,
					History:            history,
					Completions:        fake,
					Provider:           echo.New("p", "p"),
					DisableCurrentTime: true,
					Agents: []uicompletion.Agent{{
						SystemPrompt: "fixed",
						SituationFunc: func() string {
							mutex.Lock()
							defer mutex.Unlock()
							return page
						},
					}},
				})
			})
		})

		w := app.Open(t, user.SU(), "chat")
		send := func(question string, answer int) {
			t.Helper()
			w.Type(w.Find(nagotest.Label("Nachricht")), question)
			w.Click(w.Find(nagotest.Text("Senden")))
			w.WaitFor(richText(fmt.Sprintf("Antwort %d", answer)), 5*time.Second)
		}

		send("Schau dir die Seite an", 1)
		send("Und weiter?", 2)
		setPage("Route: /b")
		send("Was siehst du gerade?", 3)

		w.Find(richText("Was siehst du gerade?"))
		w.FindAll(richText("app_context")).None()
		w.FindAll(richText("Route:")).None()

		fake.mutex.Lock()
		seen := fake.seen
		fake.mutex.Unlock()

		last := seen[len(seen)-1]
		if len(last) != 5 {
			t.Fatalf("history %v: expected five messages, got %d", history, len(last))
		}
		for i, want := range []string{"Route: /a", "", "Route: /b"} {
			msg := last[i*2]
			var got []string
			for _, c := range msg.Content {
				if t, ok := c.(completion.Text); ok && t.Situation {
					got = append(got, t.Text)
				}
			}
			if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || !strings.Contains(got[0], want)) {
				t.Fatalf("history %v: message %d must carry %q, got %v", history, i*2, want, got)
			}
		}
	}
}
