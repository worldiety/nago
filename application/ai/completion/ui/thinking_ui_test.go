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

// thinkingFake records the options of every completion, of the conversation and of its sub-agents.
type thinkingFake struct {
	mutex sync.Mutex
	seen  []completion.Options
}

func (f *thinkingFake) Models(auth.Subject) iter.Seq2[model.Model, error] {
	return func(yield func(model.Model, error) bool) { yield(model.Model{ID: "fake"}, nil) }
}

func (f *thinkingFake) Complete(ctx context.Context, _ auth.Subject, opts completion.Options) (completion.Result, error) {
	f.mutex.Lock()
	f.seen = append(f.seen, opts)
	f.mutex.Unlock()

	if strings.HasPrefix(opts.System, "You are a sub-agent.") {
		return text("erledigt"), nil
	}
	return delegatingParent(ctx, opts)
}

func (f *thinkingFake) Stream(context.Context, auth.Subject, completion.Options) iter.Seq2[completion.Delta, error] {
	return nil
}

// The thinking of an agent reaches every request of the conversation and of its sub-agents, with and without a
// persisted history.
func TestChat_AgentThinkingReachesTheRequests(t *testing.T) {
	for _, history := range []bool{false, true} {
		fake := &thinkingFake{}
		var sessions session.UseCases
		if history {
			sessions = testSessions(t)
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
					Delegation:         &uicompletion.DelegationOptions{},
					Agents:             []uicompletion.Agent{{Thinking: completion.ThinkingBudgeted, ThinkingBudget: 8192}},
				})
			})
		})

		w := app.Open(t, user.SU(), "chat")
		w.Type(w.Find(nagotest.Label("Nachricht")), "Hallo")
		w.Click(w.Find(nagotest.Text("Senden")))
		w.WaitFor(richText("Alles erledigt."), 5*time.Second)

		fake.mutex.Lock()
		seen := fake.seen
		fake.mutex.Unlock()

		subAgents := 0
		for _, opts := range seen {
			if strings.HasPrefix(opts.System, "You are a sub-agent.") {
				subAgents++
			}
			// the title of a conversation asks for a few tokens and leaves the thinking to the provider
			if opts.MaxTokens == 64 {
				continue
			}
			if opts.Thinking != completion.ThinkingBudgeted || opts.ThinkingBudget != 8192 {
				t.Fatalf("history %v: a request lost the thinking of the agent: %+v", history, opts)
			}
		}

		if subAgents != 2 {
			t.Fatalf("history %v: expected two sub-agents, got %d of %d requests", history, subAgents, len(seen))
		}
	}
}
