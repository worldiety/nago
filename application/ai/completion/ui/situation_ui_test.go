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
	"go.wdy.de/nago/presentation/proto"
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

// The chat gives the model the page of the user also with the answer to a question, with an approval and with
// "Fortsetzen", when the page changed since the model read it last, and not when it stayed; with and without a
// persisted history. The page sent then counts as the last one the model read, and the user sees neither the page
// nor the prompt which continues.
func TestChat_SituationGoesWithAnswersApprovalsAndContinuation(t *testing.T) {
	approve := nagotest.Where("approve", func(n nagotest.Node) bool {
		tv, ok := n.Component.(*proto.TextView)
		return ok && (tv.Value == "Ausführen" || tv.Value == "Execute")
	})

	ways := []struct {
		name  string
		first completion.Result
		wait  nagotest.Matcher
		act   func(w *nagotest.Window)
	}{
		{
			name:  "answer",
			first: call("q1", completion.AskUserToolName, `{"question":"Welche?"}`),
			wait:  richText("Welche?"),
			act: func(w *nagotest.Window) {
				w.Type(w.Find(nagotest.Label("Eigene Antwort")), "Diese")
				w.Click(w.Find(nagotest.Text("Antworten")))
			},
		},
		{
			name:  "approval",
			first: call("w1", "write", `{}`),
			wait:  approve,
			act:   func(w *nagotest.Window) { w.Click(w.Find(approve)) },
		},
		{
			name:  "continuation",
			first: step("c1"),
			wait:  nagotest.Text("Fortsetzen"),
			act:   func(w *nagotest.Window) { w.Click(w.Find(nagotest.Text("Fortsetzen"))) },
		},
	}

	situations := func(msg completion.Message) []string {
		var got []string
		for _, c := range msg.Content {
			if t, ok := c.(completion.Text); ok && t.Situation {
				got = append(got, t.Text)
			}
		}
		return got
	}

	for _, history := range []bool{false, true} {
		for _, way := range ways {
			for _, changed := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/history=%v/changed=%v", way.name, history, changed), func(t *testing.T) {
					fake := &recording{next: func(_ context.Context, n int) (completion.Result, error) {
						if n == 1 {
							return way.first, nil
						}
						return text(fmt.Sprintf("Antwort %d", n)), nil
					}}

					var mutex sync.Mutex
					page := "Route: /a"
					write := completion.NewTool("write", "writes", func(struct{}) (struct{}, error) { return struct{}{}, nil }).AsMutating("Schreiben").RequireApproval()
					noop := completion.NewTool("noop", "does nothing", func(struct{}) (struct{}, error) { return struct{}{}, nil })
					w := openChatOptions(t, uicompletion.ChatOptions{
						Sessions:           testSessions(t),
						History:            history,
						Completions:        fake,
						Provider:           echo.New("p", "p"),
						DisableCurrentTime: true,
						AskUser:            true,
						ConfirmMarked:      true,
						MaxTurns:           1,
						Agents: []uicompletion.Agent{{
							Tools: []completion.Tool{write, noop},
							SituationFunc: func() string {
								mutex.Lock()
								defer mutex.Unlock()
								return page
							},
						}},
					})

					ask(w, "Bitte arbeiten")
					w.WaitFor(way.wait, 10*time.Second)
					if changed {
						mutex.Lock()
						page = "Route: /b"
						mutex.Unlock()
					}
					way.act(w)
					w.WaitFor(richText("Antwort 2"), 10*time.Second)

					w.FindAll(richText("app_context")).None()
					w.FindAll(richText("Route:")).None()
					w.FindAll(richText(completion.TurnLimitPrompt)).None()

					request := fake.last()
					if got := situations(request[0]); len(got) != 1 || !strings.Contains(got[0], "Route: /a") {
						t.Fatalf("the message must carry the first page, got %v", got)
					}
					got := situations(request[len(request)-1])
					if changed && (len(got) != 1 || !strings.Contains(got[0], "Route: /b")) || !changed && len(got) != 0 {
						t.Fatalf("the %s must carry the changed page only, got %v", way.name, got)
					}

					// the page sent with it is the last one the model read
					ask(w, "Und jetzt?")
					w.WaitFor(richText("Antwort 3"), 10*time.Second)
					request = fake.last()
					if got := situations(request[len(request)-1]); len(got) != 0 {
						t.Fatalf("an unchanged page must not be sent again, got %v", got)
					}
				})
			}
		}
	}
}
