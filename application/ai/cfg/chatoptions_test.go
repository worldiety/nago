// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgai

import (
	"errors"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/ai/provider/ollama"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// An embedded chat gets the same model and safety settings as the floating button.
func TestChatOptions(t *testing.T) {
	llm := newFakeOpenAI(t, "Alpha", "alpha-1")

	var mgmt Management
	// the first render of each window, because a window renders again, when the provider has listed its models
	type result struct {
		opts uicompletion.ChatOptions
		err  error
	}
	results := make(chan result, 1)
	report := func(wnd core.Window, opts uicompletion.ChatOptions, err error) {
		core.StateOf[bool](wnd, "reported").Init(func() bool {
			results <- result{opts: opts, err: err}
			return true
		})
	}

	app := nagotest.New(t, func(c *application.Configurator) {
		c.SetApplicationID("de.worldiety.chatoptionstest")
		mgmt = std.Must(Enable(c))
		c.RootView("chat", func(wnd core.Window) core.View {
			opts, err := mgmt.Assistant.ChatOptions(wnd, AssistantOptions{
				Title:          "Hilfe",
				MaxTurns:       11,
				MaxCompactions: 13,
				Agents:         []uicompletion.Agent{{Name: "a"}, {Name: "pinned", Model: "own", MaxTokens: 7, Thinking: completion.ThinkingOff}},
			})
			report(wnd, opts, err)
			return ui.Text("chat")
		})
		c.RootView("marked", func(wnd core.Window) core.View {
			opts, err := mgmt.Assistant.ChatOptions(wnd, AssistantOptions{Confirmation: ConfirmationMarked})
			report(wnd, opts, err)
			return ui.Text("marked")
		})
	})

	cfg := app.Configurator()
	secrets := std.Must(cfg.SecretManagement())
	id := std.Must(secrets.UseCases.CreateSecret(user.SU(), ollama.Settings{Name: "Alpha", BaseURL: llm.URL + "/v1"}))
	if err := secrets.UseCases.UpdateMySecretGroups(user.SU(), id, []group.ID{group.System}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, _, err := mgmt.Assistant.Resolve(user.SU(), AssistantSettings{}); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("provider not loaded")
		}
		time.Sleep(10 * time.Millisecond)
	}

	store := func(s AssistantSettings) {
		t.Helper()
		if err := std.Must(cfg.SettingsManagement()).UseCases.StoreGlobal(user.SU(), s); err != nil {
			t.Fatal(err)
		}
	}

	open := func(subject auth.Subject, path core.NavigationPath) (uicompletion.ChatOptions, error) {
		t.Helper()
		app.Open(t, subject, path)
		res := <-results
		return res.opts, res.err
	}

	opts, optsErr := open(nil, "chat")
	if !errors.Is(optsErr, ErrAssistantNotSignedIn) {
		t.Fatalf("expected not signed in, got %v", optsErr)
	}

	// the window context comes from the subject, and only a subject of the application carries its services
	store(AssistantSettings{ReadOnly: true})
	opts, optsErr = open(cfg.SysUser(), "chat")
	if optsErr != nil {
		t.Fatal(optsErr)
	}

	if !opts.ReadOnly || !opts.ConfirmMutations || opts.Title != "Hilfe" || opts.Completions == nil || opts.Provider == nil {
		t.Fatalf("the operator settings are missing: %+v", opts)
	}

	if opts.MaxTurns != 11 || opts.MaxCompactions != 13 {
		t.Fatalf("the limits of a run are missing: %d and %d", opts.MaxTurns, opts.MaxCompactions)
	}

	if len(opts.ServerTools) != 0 {
		t.Fatalf("the web research must be off by default: %+v", opts.ServerTools)
	}

	// an embedded chat keeps its own input field, only the floating assistant follows Assistant.Open
	if opts.Open != nil || opts.Draft != nil {
		t.Fatal("ChatOptions must not share the states of the floating assistant")
	}

	if a := opts.Agents[0]; a.Model != "alpha-1" || a.MaxTokens != DefaultAssistantMaxTokens {
		t.Fatalf("the agent did not get the operator's model: %+v", a)
	}

	if a := opts.Agents[1]; a.Model != "own" || a.MaxTokens != 7 {
		t.Fatalf("a pinned agent must keep its model: %+v", a)
	}

	if a := opts.Agents[0]; a.Thinking != completion.ThinkingAuto || a.ThinkingBudget != 0 {
		t.Fatalf("without a choice, the thinking must be left to the provider: %+v", a)
	}

	// the operator's thinking applies to every agent, which does not set its own
	store(AssistantSettings{Thinking: ThinkingChoiceHigh})
	opts, optsErr = open(cfg.SysUser(), "chat")
	if a := opts.Agents[0]; optsErr != nil || a.Thinking != completion.ThinkingBudgeted || a.ThinkingBudget != thinkingBudgetHigh {
		t.Fatalf("the agent did not get the operator's thinking: %+v %v", a, optsErr)
	}
	if a := opts.Agents[1]; a.Thinking != completion.ThinkingOff {
		t.Fatalf("an agent with its own thinking must keep it: %+v", a)
	}

	// the operator may allow reading the linked pages without allowing a search
	store(AssistantSettings{WebFetch: true})
	opts, optsErr = open(cfg.SysUser(), "chat")
	if optsErr != nil || len(opts.ServerTools) != 1 || opts.ServerTools[0].Kind != completion.WebFetch {
		t.Fatalf("expected the operator's web fetch only: %+v %v", opts.ServerTools, optsErr)
	}

	store(AssistantSettings{SkipConfirmation: true})
	opts, optsErr = open(cfg.SysUser(), "chat")
	if optsErr != nil || opts.ConfirmMutations || opts.ReadOnly {
		t.Fatalf("the confirmation must follow the operator: %+v %v", opts, optsErr)
	}

	// an assistant which confirms only marked tools ignores the operator's default of confirming everything
	store(AssistantSettings{})
	opts, optsErr = open(cfg.SysUser(), "marked")
	if optsErr != nil || opts.ConfirmMutations || !opts.ConfirmMarked {
		t.Fatalf("expected only marked tools to be confirmed: %+v %v", opts, optsErr)
	}

	// the operator may confirm only marked tools for every assistant which follows the global settings
	store(AssistantSettings{ConfirmMarkedOnly: true})
	opts, optsErr = open(cfg.SysUser(), "chat")
	if optsErr != nil || opts.ConfirmMutations || !opts.ConfirmMarked {
		t.Fatalf("expected the operator's choice of marked tools only: %+v %v", opts, optsErr)
	}

	store(AssistantSettings{Hidden: true})
	opts, optsErr = open(cfg.SysUser(), "chat")
	if !errors.Is(optsErr, ErrAssistantHidden) {
		t.Fatalf("expected hidden, got %v", optsErr)
	}
}
