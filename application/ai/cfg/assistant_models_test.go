// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgai

import (
	"errors"
	"fmt"
	"iter"
	"sync"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// slowProvider answers the question for its models not before it is released, like a provider over a slow network.
type slowProvider struct {
	fakeProvider
	mutex sync.Mutex
	gate  chan struct{}
	err   error
	asked int
}

func newSlowProvider(t *testing.T, id provider.ID, models ...model.ID) *slowProvider {
	p := &slowProvider{fakeProvider: fakeProvider{id: id, models: models}, gate: make(chan struct{})}
	t.Cleanup(p.release)
	return p
}

func (p *slowProvider) Completions() option.Opt[completion.Completions] {
	return option.Some[completion.Completions](p)
}

func (p *slowProvider) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	return func(yield func(model.Model, error) bool) {
		p.mutex.Lock()
		p.asked++
		gate, err := p.gate, p.err
		p.mutex.Unlock()

		<-gate
		if err != nil {
			yield(model.Model{}, err)
			return
		}

		p.fakeProvider.Models(subject)(yield)
	}
}

// release answers the waiting questions and the later ones right away.
func (p *slowProvider) release() {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	select {
	case <-p.gate:
	default:
		close(p.gate)
	}
}

// block lets the later questions wait again and answers them with err, if it is not nil.
func (p *slowProvider) block(err error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	p.gate = make(chan struct{})
	p.err = err
}

func (p *slowProvider) count() int {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	return p.asked
}

// slowAssistant is an application, whose page has the assistant button and shows how it has been resolved.
func slowAssistant(t *testing.T, providers ...provider.Provider) (*nagotest.App, *Assistant) {
	t.Helper()

	var mgmt Management
	app := nagotest.New(t, func(c *application.Configurator) {
		c.SetApplicationID("de.worldiety.slowassistanttest")
		mgmt = std.Must(Enable(c))
		mgmt.Assistant.useCases.FindAllProvider = func(auth.Subject) iter.Seq2[provider.Provider, error] {
			return func(yield func(provider.Provider, error) bool) {
				for _, p := range providers {
					if !yield(p, nil) {
						return
					}
				}
			}
		}

		c.RootView("page", func(wnd core.Window) core.View {
			resolved := "hidden"
			opts, err := mgmt.Assistant.ChatOptions(wnd, AssistantOptions{Agents: []uicompletion.Agent{{Name: "a"}}})
			if err == nil {
				resolved = fmt.Sprintf("%s/%q", opts.Provider.Identity(), opts.Agents[0].Model)
			}

			return ui.VStack(
				ui.Text("resolved: "+resolved),
				mgmt.Assistant.Button(wnd, AssistantOptions{Label: "Assistent"}),
			)
		})
	})

	return app, mgmt.Assistant
}

func choose(t *testing.T, app *nagotest.App, choice ModelChoice) {
	t.Helper()

	store := std.Must(app.Configurator().SettingsManagement()).UseCases.StoreGlobal
	if err := store(user.SU(), settings.GlobalSettings(AssistantSettings{Model: choice})); err != nil {
		t.Fatal(err)
	}
}

// The assistant button is on every page, thus a page must not wait for the provider to list its models.
func TestAssistant_PageDoesNotWaitForTheModels(t *testing.T) {
	p := newSlowProvider(t, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1", "claude-sonnet", "claude-haiku")
	app, _ := slowAssistant(t, p)

	// the chat finds the default model on its own, until it is known here
	w := app.Open(t, app.Configurator().SysUser(), "page")
	w.Find(nagotest.Text(`resolved: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1/""`))
	w.Click(w.Find(nagotest.Label("Assistent")))
	w.Find(nagotest.Label("Nachricht"))

	// other windows do not wait either
	other := app.Open(t, app.Configurator().SysUser(), "page")
	other.Find(nagotest.Label("Assistent"))

	// the windows render again on their own, when the provider has answered
	p.release()
	w.WaitFor(nagotest.Text(`resolved: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1/"claude-sonnet"`), 10*time.Second)
	other.WaitFor(nagotest.Text(`resolved: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1/"claude-sonnet"`), 10*time.Second)
	w.Find(nagotest.Label("Nachricht"))

	if n := p.count(); n != 1 {
		t.Fatalf("all windows must share a single listing, got %d", n)
	}
}

// An expired list is used, until the provider has answered again.
func TestAssistant_ExpiredModelsAreUsedMeanwhile(t *testing.T) {
	p := newSlowProvider(t, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1", "claude-sonnet")
	app, assistant := slowAssistant(t, p)
	p.release()
	if _, _, err := assistant.Resolve(user.SU(), AssistantSettings{}); err != nil {
		t.Fatal(err)
	}

	p.block(errors.New("the token is wrong"))
	assistant.Forget()

	w := app.Open(t, app.Configurator().SysUser(), "page")
	w.Find(nagotest.Text(`resolved: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1/"claude-sonnet"`))
	w.Find(nagotest.Label("Assistent"))

	// without a list, the assistant is hidden
	p.release()
	w.WaitFor(nagotest.Text("resolved: hidden"), 10*time.Second)
	w.FindAll(nagotest.Label("Assistent")).None()

	// and comes back on its own, after the token has been fixed
	p.block(nil)
	assistant.Forget()
	w.Reload()
	w.Find(nagotest.Text("resolved: hidden"))
	p.release()
	w.WaitFor(nagotest.Text(`resolved: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1/"claude-sonnet"`), 10*time.Second)
	w.Find(nagotest.Label("Assistent"))
}

// A model id without its provider needs the lists of several providers, because a message must not go to the wrong one.
func TestAssistant_BareModelWaitsForItsProvider(t *testing.T) {
	first := newSlowProvider(t, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1", "claude-sonnet")
	second := newSlowProvider(t, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1", "gpt-5")
	app, _ := slowAssistant(t, first, second)
	choose(t, app, "gpt-5")

	w := app.Open(t, app.Configurator().SysUser(), "page")
	w.Find(nagotest.Text("resolved: hidden"))
	first.release()
	second.release()
	w.WaitFor(nagotest.Text(`resolved: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1/"gpt-5"`), 10*time.Second)
	w.Find(nagotest.Label("Assistent"))
}

// A model id without its provider needs no list, if there is only one provider, which could offer it.
func TestAssistant_BareModelOfTheOnlyProvider(t *testing.T) {
	p := newSlowProvider(t, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1", "claude-sonnet")
	app, _ := slowAssistant(t, p)
	choose(t, app, "claude-alias")

	w := app.Open(t, app.Configurator().SysUser(), "page")
	w.Find(nagotest.Text(`resolved: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1/"claude-alias"`))
	if n := p.count(); n != 0 {
		t.Fatalf("the list is not needed, but has been asked for %d times", n)
	}
}

// Settings, which are saved while a provider lists its models, must not be answered by the outdated list for long.
func TestModelCache_ForgetWhileListing(t *testing.T) {
	var c modelCache
	listing := func(gate chan struct{}, id model.ID) func() ([]model.Model, error) {
		return func() ([]model.Model, error) {
			<-gate
			return []model.Model{{ID: id}}, nil
		}
	}

	former, next := make(chan struct{}), make(chan struct{})
	ask := func(gate chan struct{}, id model.ID) chan model.ID {
		res := make(chan model.ID, 1)
		c.mutex.Lock()
		l := c.listing(listing(gate, id))
		c.mutex.Unlock()
		go func() {
			<-l.done
			res <- l.models[0].ID
		}()
		return res
	}

	known := func() string {
		c.mutex.Lock()
		defer c.mutex.Unlock()
		return fmt.Sprintf("%v %v expired=%v", c.known, c.models, !time.Now().Before(c.until))
	}

	first := ask(former, "former")
	c.forget()
	second := ask(next, "next")

	// the caller of the former listing gets its answer, the cache only for lack of a better one
	close(former)
	if id := <-first; id != "former" {
		t.Fatalf("unexpected answer %s", id)
	}
	if got, want := known(), fmt.Sprintf("true %v expired=true", []model.Model{{ID: "former"}}); got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}

	close(next)
	if id := <-second; id != "next" {
		t.Fatalf("unexpected answer %s", id)
	}
	if got, want := known(), fmt.Sprintf("true %v expired=false", []model.Model{{ID: "next"}}); got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}
}

// A provider, which panics, must neither crash the application nor let its callers wait forever.
func TestModelCache_Panic(t *testing.T) {
	var c modelCache
	if _, err := c.list(func() ([]model.Model, error) { panic("broken provider") }); err == nil {
		t.Fatal("expected an error")
	}
}

// eagerCompletions ask for the models already when they create the sequence.
type eagerCompletions struct {
	fakeProvider
	asked *int
}

func (c eagerCompletions) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	*c.asked++
	return c.fakeProvider.Models(subject)
}

// A page creates the function on each rendering, thus this alone must not ask the provider.
func TestListModels_AsksLate(t *testing.T) {
	asked := 0
	p := fakeProvider{id: "p", models: []model.ID{"m"}}
	list := listModels(nil, Candidate{Provider: p, Completions: eagerCompletions{fakeProvider: p, asked: &asked}})
	if asked != 0 {
		t.Fatal("the provider must not be asked yet")
	}

	if models, err := list(); err != nil || len(models) != 1 || asked != 1 {
		t.Fatalf("unexpected models: %v %v, asked %d times", models, err, asked)
	}
}
