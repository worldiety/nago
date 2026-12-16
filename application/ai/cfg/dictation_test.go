// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgai

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/form"
)

const (
	chatProviderID   provider.ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1"
	speechProviderID provider.ID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
	brokenProviderID provider.ID = "ccccccccccccccccccccccccccccccc1"
)

// speechProvider only turns speech into text.
type speechProvider struct {
	fakeProvider
	err error
}

func (p speechProvider) Completions() option.Opt[completion.Completions] {
	return option.None[completion.Completions]()
}

func (p speechProvider) Transcriptions() option.Opt[transcription.Transcriptions] {
	return option.Some[transcription.Transcriptions](p)
}

func (p speechProvider) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	if p.err != nil {
		return func(yield func(model.Model, error) bool) { yield(model.Model{}, p.err) }
	}

	return p.fakeProvider.Models(subject)
}

func (p speechProvider) Transcribe(context.Context, auth.Subject, transcription.Options) (transcription.Result, error) {
	return transcription.Result{}, nil
}

func dictationProviders(err error) ai.UseCases {
	return ai.UseCases{FindAllProvider: func(auth.Subject) iter.Seq2[provider.Provider, error] {
		return func(yield func(provider.Provider, error) bool) {
			if err != nil {
				yield(nil, err)
				return
			}

			_ = yield(fakeProvider{id: chatProviderID, models: []model.ID{"claude"}}, nil) &&
				yield(speechProvider{fakeProvider: fakeProvider{id: speechProviderID, models: []model.ID{"ear-1", "ear-2"}}}, nil) &&
				yield(speechProvider{fakeProvider: fakeProvider{id: brokenProviderID}, err: errors.New("wrong token")}, nil)
		}
	}}
}

// The operator chooses the model of the microphone, and a provider which is gone only takes the microphone away.
func TestAssistant_Dictation(t *testing.T) {
	tests := []struct {
		name   string
		choice ModelChoice
		err    error
		want   model.ID
	}{
		{name: "not chosen, and no model is known to be one for speech"},
		{name: "off", choice: TranscriptionOff},
		{name: "chosen", choice: NewModelChoice(speechProviderID, "ear-2"), want: "ear-2"},
		{name: "model with a slash", choice: NewModelChoice(speechProviderID, "openai/ear"), want: "openai/ear"},
		// the list of the models is not needed to show the microphone
		{name: "unreachable", choice: NewModelChoice(brokenProviderID, "ear"), want: "ear"},
		{name: "provider without speech", choice: NewModelChoice(chatProviderID, "claude")},
		{name: "provider is gone", choice: NewModelChoice("ddddddddddddddddddddddddddddddd1", "ear")},
		{name: "providers are not allowed", choice: NewModelChoice(speechProviderID, "ear-1"), err: errors.New("denied")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &Assistant{useCases: dictationProviders(tt.err)}
			opts := Dictation{Language: "de", Keywords: []string{"Nago"}, MaxDuration: time.Minute}
			got := a.dictation(nil, AssistantSettings{Transcription: tt.choice}, opts, func(tr transcriber) ([]model.Model, error) {
				if tt.choice != "" {
					t.Error("the models are only needed without a choice")
				}

				return a.transcriptionModels(nil, tr)
			})
			if (got != nil) != (tt.want != "") {
				t.Fatalf("unexpected microphone: %+v", got)
			}

			if got != nil && (got.Transcriptions == nil || got.Model != tt.want || got.Language != "de" || len(got.Keywords) != 1 || got.MaxDuration != time.Minute) {
				t.Fatalf("unexpected options: %+v", got)
			}
		})
	}
}

// Without a choice of the operator, the first model, which is obviously one for speech, gives the chat its microphone.
func TestAssistant_DefaultDictation(t *testing.T) {
	const a, b = speechProviderID, brokenProviderID
	type answers map[provider.ID]any // the models or the error
	voxtral := []model.Model{{ID: "voxtral-mini-latest"}}

	tests := []struct {
		name  string
		steps []answers // the microphone of the last step counts
		off   bool
		want  ModelChoice
	}{
		{name: "by id", steps: []answers{{a: []model.Model{{ID: "ear"}, {ID: "Voxtral-Mini"}, {ID: "voxtral-small"}}}}, want: NewModelChoice(a, "Voxtral-Mini")},
		{name: "by name", steps: []answers{{a: []model.Model{{ID: "m1", Name: "Deutsche Transkription"}}}}, want: NewModelChoice(a, "m1")},
		{name: "by english name", steps: []answers{{a: []model.Model{{ID: "m1", Name: "Audio Transcription"}}}}, want: NewModelChoice(a, "m1")},
		{name: "openai", steps: []answers{{a: []model.Model{{ID: "gpt-transcribe"}, {ID: "whisper-1"}}}}, want: NewModelChoice(a, "gpt-transcribe")},
		{name: "whisper", steps: []answers{{a: []model.Model{{ID: "ear"}, {ID: "m1", Name: "Whisper Large"}}}}, want: NewModelChoice(a, "m1")},
		{name: "others stay with the operator", steps: []answers{{a: []model.Model{{ID: "ear"}, {ID: "canary-asr"}}}}},
		{name: "no models", steps: []answers{{}}},
		{name: "second provider", steps: []answers{{a: []model.Model{{ID: "ear"}}, b: voxtral}}, want: NewModelChoice(b, "voxtral-mini-latest")},
		{name: "broken provider does not hide the next", steps: []answers{{a: errors.New("wrong token"), b: voxtral}}, want: NewModelChoice(b, "voxtral-mini-latest")},
		{name: "waits for an earlier provider", steps: []answers{{a: errModelsUnknown, b: voxtral}}},
		{name: "turned off", steps: []answers{{a: voxtral}}, off: true},
		{name: "failing later keeps the microphone", steps: []answers{{a: voxtral}, {a: errors.New("timeout")}}, want: NewModelChoice(a, "voxtral-mini-latest")},
		{name: "model is gone", steps: []answers{{a: voxtral}, {}, {a: errors.New("timeout")}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assistant := &Assistant{useCases: dictationProviders(nil)}
			cfg := AssistantSettings{}
			if tt.off {
				cfg.Transcription = TranscriptionOff
			}

			var got ModelChoice
			for _, step := range tt.steps {
				var asked provider.ID
				opts := assistant.dictation(nil, cfg, Dictation{}, func(tr transcriber) ([]model.Model, error) {
					asked = tr.provider.Identity()
					if err, ok := step[asked].(error); ok {
						return nil, err
					}

					models, _ := step[asked].([]model.Model)
					return models, nil
				})

				got = ""
				if opts != nil {
					got = NewModelChoice(asked, opts.Model)
					if p := opts.Transcriptions.(speechProvider); p.id != asked {
						t.Fatalf("the model belongs to %s, not to %s", asked, p.id)
					}
				}
			}

			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// slowSpeech turns speech into text, but takes its time to list its models.
type slowSpeech struct{ *slowProvider }

func (p slowSpeech) Transcriptions() option.Opt[transcription.Transcriptions] {
	return option.Some[transcription.Transcriptions](p)
}

func (p slowSpeech) Transcribe(context.Context, auth.Subject, transcription.Options) (transcription.Result, error) {
	return transcription.Result{}, nil
}

// The microphone appears on its own, when the provider has answered. Until then, the page does not wait for it.
func TestAssistant_DefaultDictationAppears(t *testing.T) {
	p := newSlowProvider(t, speechProviderID, "voxtral-mini-latest")
	app, _ := slowAssistant(t, slowSpeech{p})

	w := app.Open(t, app.Configurator().SysUser(), "page")
	w.Click(w.Find(nagotest.Label("Assistent")))
	w.Find(nagotest.Label("Nachricht"))
	w.FindAll(nagotest.Type[*proto.AudioRecorder]()).None()

	p.release()
	w.WaitFor(nagotest.Type[*proto.AudioRecorder](), 10*time.Second)

	// the operator can still turn it off
	store := std.Must(app.Configurator().SettingsManagement()).UseCases.StoreGlobal
	if err := store(user.SU(), settings.GlobalSettings(AssistantSettings{Transcription: TranscriptionOff})); err != nil {
		t.Fatal(err)
	}

	w = app.Open(t, app.Configurator().SysUser(), "page")
	w.Click(w.Find(nagotest.Label("Assistent")))
	w.Find(nagotest.Label("Nachricht"))
	w.FindAll(nagotest.Type[*proto.AudioRecorder]()).None()
}

// An input field of the application gets the same microphone as the chat, also if the assistant itself is hidden.
func TestAssistant_DictationOptions(t *testing.T) {
	p := newSlowProvider(t, speechProviderID, "ear", "voxtral-mini-latest")
	var mgmt Management
	app := nagotest.New(t, func(c *application.Configurator) {
		c.SetApplicationID("de.worldiety.dictationoptionstest")
		mgmt = std.Must(Enable(c))
		mgmt.Assistant.useCases.FindAllProvider = func(subject auth.Subject) iter.Seq2[provider.Provider, error] {
			return func(yield func(provider.Provider, error) bool) {
				if err := subject.Audit(ai.PermFindAllProvider); err != nil {
					yield(nil, err)
					return
				}

				yield(slowSpeech{p}, nil)
			}
		}

		c.RootView("page", func(wnd core.Window) core.View {
			show := func(name string, opts *uicompletion.DictationOptions) core.View {
				if opts == nil {
					return ui.Text(name + ": none")
				}

				if _, ok := opts.Transcriptions.(slowSpeech); !ok {
					t.Errorf("unexpected transcriptions: %T", opts.Transcriptions)
				}

				language := opts.Language
				if language == wnd.Locale().String() {
					language = "locale"
				}

				return ui.Text(fmt.Sprintf("%s: %s %s %v %v", name, opts.Model, language, opts.Keywords, opts.MaxDuration))
			}

			return ui.VStack(
				show("window", mgmt.Assistant.DictationOptions(wnd, Dictation{})),
				show("own", mgmt.Assistant.DictationOptions(wnd, Dictation{Language: "und", Keywords: []string{"Nago"}, MaxDuration: time.Minute})),
			)
		})
	})

	// rendering does not wait for the provider, and the microphone appears on its own
	w := app.Open(t, app.Configurator().SysUser(), "page")
	w.Find(nagotest.Text("window: none"))
	p.release()
	w.WaitFor(nagotest.Text("window: voxtral-mini-latest locale [] 0s"), 10*time.Second)
	w.Find(nagotest.Text("own: voxtral-mini-latest und [Nago] 1m0s"))

	// nobody is signed in
	w = app.Open(t, nil, "page")
	w.Find(nagotest.Text("window: none"))

	store := std.Must(app.Configurator().SettingsManagement()).UseCases.StoreGlobal
	for _, tt := range []struct {
		settings AssistantSettings
		want     string
	}{
		{settings: AssistantSettings{Transcription: TranscriptionOff}, want: "own: none"},
		{settings: AssistantSettings{Transcription: NewModelChoice(speechProviderID, "ear")}, want: "own: ear und [Nago] 1m0s"},
		{settings: AssistantSettings{Transcription: NewModelChoice(speechProviderID, "ear"), Hidden: true}, want: "own: ear und [Nago] 1m0s"},
	} {
		if err := store(user.SU(), settings.GlobalSettings(tt.settings)); err != nil {
			t.Fatal(err)
		}

		w = app.Open(t, app.Configurator().SysUser(), "page")
		w.Find(nagotest.Text(tt.want))
	}
}

// The settings offer the models of all providers, which turn speech into text, and the choice shows the microphone.
func TestAssistant_TranscriptionSetting(t *testing.T) {
	var mgmt Management
	app := nagotest.New(t, func(c *application.Configurator) {
		c.SetApplicationID("de.worldiety.dictationtest")
		mgmt = std.Must(Enable(c))
		mgmt.Assistant.useCases.FindAllProvider = dictationProviders(nil).FindAllProvider

		c.RootView("page", func(wnd core.Window) core.View {
			if _, ok := core.FromContext[form.Source](wnd.Context(), SourceAssistantTranscriptionModels); !ok {
				t.Error("the source of the picker is missing")
			}

			opts, err := mgmt.Assistant.ChatOptions(wnd, AssistantOptions{Agents: []uicompletion.Agent{{Name: "a"}}})
			if err != nil {
				t.Error(err)
			}
			if opts.Dictation != nil {
				return ui.Text("microphone " + string(opts.Dictation.Model))
			}

			return ui.Text("no microphone")
		})
	})

	w := app.Open(t, app.Configurator().SysUser(), "page")
	w.WaitFor(nagotest.Text("no microphone"), 5*time.Second)
	want := []transcriptionOption{
		{choice: TranscriptionOff, label: "Aus"},
		{choice: NewModelChoice(speechProviderID, "ear-1"), label: string(speechProviderID) + " · ear-1"},
		{choice: NewModelChoice(speechProviderID, "ear-2"), label: string(speechProviderID) + " · ear-2"},
	}
	if got := mgmt.Assistant.transcriptionOptions(user.SU()); !slices.Equal(got, want) {
		t.Fatalf("unexpected choices: %v", got)
	}

	sets := std.Must(app.Configurator().SettingsManagement())
	if err := sets.UseCases.StoreGlobal(user.SU(), settings.GlobalSettings(AssistantSettings{Transcription: NewModelChoice(speechProviderID, "ear-2")})); err != nil {
		t.Fatal(err)
	}

	w = app.Open(t, app.Configurator().SysUser(), "page")
	w.WaitFor(nagotest.Text("microphone ear-2"), 5*time.Second)
}
