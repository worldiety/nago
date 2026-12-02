// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
)

// The situation of the user goes before a message, when it changed, and the conversation before it stays the prefix
// of every later request, as the cache of the provider and the thinking of the model need it.
func TestAppendSituation(t *testing.T) {
	uc, repo, _ := newTestUseCases(t)
	subject := user.SU()
	fake := &fakeCompletions{}

	s, err := uc.Create(subject, CreateOptions{Model: model.ID("fake-model"), System: "fixed"})
	if err != nil {
		t.Fatal(err)
	}

	var requests [][]completion.Message
	for _, turn := range []struct{ question, situation string }{
		{"behebe den Fehler", "Route: /a"},
		{"und jetzt?", "Route: /a"},
		{"was siehst du gerade?", "Route: /b"},
	} {
		if _, err := uc.Append(subject, s.ID, AppendOptions{
			Completions: fake,
			Situation:   turn.situation,
			Input:       []completion.Content{completion.Text{Text: turn.question}},
		}); err != nil {
			t.Fatal(err)
		}
		if fake.lastOptions.System != "fixed" {
			t.Fatalf("the system prompt must stay, got %q", fake.lastOptions.System)
		}
		requests = append(requests, fake.lastOptions.Messages)
	}

	situations := func(msg completion.Message) []string {
		var res []string
		for _, c := range msg.Content {
			if t, ok := c.(completion.Text); ok && t.Situation {
				res = append(res, t.Text)
			}
		}
		return res
	}

	last := requests[2]
	if got := situations(last[0]); len(got) != 1 || !strings.Contains(got[0], "Route: /a") {
		t.Fatalf("the first message must carry the first page, got %v", got)
	}
	if got := situations(last[2]); len(got) != 0 {
		t.Fatalf("an unchanged page must not be sent again, got %v", got)
	}
	if got := situations(last[4]); len(got) != 1 || !strings.Contains(got[0], "Route: /b") {
		t.Fatalf("the changed page must be sent, got %v", got)
	}

	for i := 1; i < len(requests); i++ {
		prev, _ := json.Marshal(requests[i-1])
		next, _ := json.Marshal(requests[i][:len(requests[i-1])])
		if string(prev) != string(next) {
			t.Fatalf("request %d must begin with request %d:\n%s\n%s", i, i-1, prev, next)
		}
	}

	reloaded, err := repo.FindByID(s.ID)
	if err != nil || reloaded.IsNone() {
		t.Fatal(err)
	}
	if got := reloaded.Unwrap().Preview(); got != "behebe den Fehler" {
		t.Fatalf("the preview must show what the user wrote, got %q", got)
	}
	if got := situations(reloaded.Unwrap().Messages[4]); len(got) != 1 {
		t.Fatalf("the situation must be kept with the session, got %v", got)
	}
}

// recordingCompletions answers with the queued results in order and records the messages of every request.
type recordingCompletions struct {
	scriptedCompletions
	requests [][]completion.Message
}

func (r *recordingCompletions) Complete(ctx context.Context, subject auth.Subject, opts completion.Options) (completion.Result, error) {
	r.requests = append(r.requests, opts.Messages)
	return r.scriptedCompletions.Complete(ctx, subject, opts)
}

// The situation of the user goes with the answer to a question, after the tool result, when it changed since the
// model read it last, and stays with the session; an unchanged or empty one is not sent again.
func TestResolveSituation(t *testing.T) {
	situations := func(msg completion.Message) []string {
		var res []string
		for _, c := range msg.Content {
			if t, ok := c.(completion.Text); ok && t.Situation {
				res = append(res, t.Text)
			}
		}
		return res
	}

	for _, row := range []struct {
		name, situation string
		want            bool
	}{
		{"changed", "Route: /b", true},
		{"unchanged", "Route: /a", false},
		{"none", "", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			uc, repo, _ := newTestUseCases(t)
			subject := user.SU()
			tools := []completion.Tool{completion.NewAskUserTool()}
			fake := &recordingCompletions{scriptedCompletions: scriptedCompletions{results: []completion.Result{askResult(), answerResult("done")}}}

			s, err := uc.Create(subject, CreateOptions{Model: "fake-model"})
			if err != nil {
				t.Fatal(err)
			}
			s, err = uc.Append(subject, s.ID, AppendOptions{Completions: fake, Tools: tools, Situation: "Route: /a", Input: []completion.Content{completion.Text{Text: "go"}}})
			if err != nil || s.Pending == nil {
				t.Fatalf("expected a pending question, got %+v %v", s.Pending, err)
			}

			resolved, err := uc.Resolve(subject, s.ID, ResolveOptions{
				Run:         AppendOptions{Completions: fake, Tools: tools, Situation: row.situation},
				Revision:    s.PendingRevision,
				Resolutions: []completion.Resolution{{CallID: "q1", Answer: "the red one"}},
			})
			if err != nil {
				t.Fatal(err)
			}

			request := fake.requests[len(fake.requests)-1]
			answer := request[len(request)-1]
			if _, ok := answer.Content[0].(completion.ToolResult); !ok {
				t.Fatalf("the answer must begin with the tool result, got %+v", answer.Content)
			}

			got := situations(answer)
			if row.want && (len(got) != 1 || !strings.Contains(got[0], row.situation)) || !row.want && len(got) != 0 {
				t.Fatalf("situation sent = %v, want %v", got, row.want)
			}

			reloaded, err := repo.FindByID(resolved.ID)
			if err != nil || reloaded.IsNone() {
				t.Fatal(err)
			}
			if kept := situations(reloaded.Unwrap().Messages[2]); len(kept) != len(got) {
				t.Fatalf("the session must keep what the model read, got %v", kept)
			}
		})
	}
}
