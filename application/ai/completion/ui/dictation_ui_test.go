// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion_test

import (
	"context"
	"errors"
	"iter"
	"sync"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider/echo"
	"go.wdy.de/nago/application/ai/session"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// heard answers a transcription.
type heard struct {
	text string
	err  error
}

// ears are transcriptions, which wait for the test to tell, what they have heard.
type ears struct {
	mutex   sync.Mutex
	opts    []transcription.Options
	audio   []string
	stopped int
	answer  chan heard
}

func (e *ears) Models(auth.Subject) iter.Seq2[model.Model, error] {
	return func(func(model.Model, error) bool) {}
}

func (e *ears) Transcribe(ctx context.Context, _ auth.Subject, opts transcription.Options) (transcription.Result, error) {
	buf, err := opts.Audio.Read()
	if err != nil {
		return transcription.Result{}, err
	}

	e.mutex.Lock()
	e.opts = append(e.opts, opts)
	e.audio = append(e.audio, string(buf))
	e.mutex.Unlock()

	select {
	case h := <-e.answer:
		return transcription.Result{Text: h.text, Model: opts.Model}, h.err
	case <-ctx.Done():
		e.mutex.Lock()
		e.stopped++
		e.mutex.Unlock()
		return transcription.Result{}, ctx.Err()
	}
}

const transcribingText = "… Sprache wird in Text umgewandelt"

// dictate opens a chat with the microphone and returns the messages sent to the model as well.
func dictate(t *testing.T, opts *uicompletion.DictationOptions) (*nagotest.Window, func() []completion.Message) {
	t.Helper()

	var mutex sync.Mutex
	var sent []completion.Message
	comps := &chatFake{parent: func(_ context.Context, opts completion.Options) (completion.Result, error) {
		mutex.Lock()
		defer mutex.Unlock()
		sent = opts.Messages
		return text("ok"), nil
	}}

	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.uicompletion.dictationtest")
		cfg.RootView("chat", func(wnd core.Window) core.View {
			return uicompletion.Chat(wnd, uicompletion.ChatOptions{
				Sessions:           session.UseCases{},
				Completions:        comps,
				Provider:           echo.New("p", "p"),
				DisableCurrentTime: true,
				Dictation:          opts,
			})
		})
	})

	return app.Open(t, user.SU(), "chat"), func() []completion.Message {
		mutex.Lock()
		defer mutex.Unlock()
		return sent
	}
}

var (
	recorder     = nagotest.Type[*proto.AudioRecorder]()
	messageField = nagotest.Label("Nachricht")
	sound        = nagotest.File("recording.wav", []byte("sound"))
)

// waitForDoubleClick waits, until a button takes a click, which has just replaced another one.
func waitForDoubleClick() {
	time.Sleep(600 * time.Millisecond)
}

func draftOf(w *nagotest.Window) string {
	return string(w.Find(messageField).Node().Component.(*proto.TextField).Value)
}

// The spoken text is appended to the draft and is sent only by the user.
func TestChat_Dictation(t *testing.T) {
	e := &ears{answer: make(chan heard)}
	w, sent := dictate(t, &uicompletion.DictationOptions{Transcriptions: e, Model: "ear-1", Keywords: []string{"Nago"}, MaxDuration: time.Minute})

	if rec := w.Find(recorder).Node().Component.(*proto.AudioRecorder); rec.MaxDuration != 60 {
		t.Fatalf("unexpected duration: %v", rec.MaxDuration)
	}

	w.Type(w.Find(messageField), "Hallo,")
	w.RecordAudio(w.Find(recorder), sound)
	w.WaitFor(nagotest.Text(transcribingText), 5*time.Second)
	w.FindAll(recorder).None()
	w.FindAll(nagotest.Text("Senden")).None()
	if !w.Find(messageField).Node().Component.(*proto.TextField).Disabled {
		t.Fatal("the input must be disabled, until the text is there")
	}

	e.answer <- heard{text: " wie geht es dir? \n"}
	w.WaitFor(nagotest.Text("Senden"), 5*time.Second)
	w.Find(recorder)
	if got := draftOf(w); got != "Hallo, wie geht es dir?" {
		t.Fatalf("unexpected draft: %q", got)
	}
	if len(sent()) != 0 {
		t.Fatal("the text must not be sent by itself")
	}

	id := string(w.Find(messageField).Node().Component.(*proto.TextField).Id)
	for deadline := time.Now().Add(5 * time.Second); w.Focused() != id; w.Settle() {
		if time.Now().After(deadline) {
			t.Fatalf("the input must get the focus, but %q has it", w.Focused())
		}
	}

	opts := e.opts[0]
	if opts.Model != "ear-1" || len(opts.Keywords) != 1 || opts.LanguageCode() == "" || opts.Audio.Type() != "audio/wav" || e.audio[0] != "sound" {
		t.Fatalf("unexpected request: %+v", opts)
	}

	waitForDoubleClick()
	w.Click(w.Find(nagotest.Text("Senden")))
	w.WaitFor(richText("ok"), 5*time.Second)
	if len(sent()) == 0 {
		t.Fatal("the message must be sent")
	}
}

// As long as the user records, the recorder has the row for itself and nothing is sent.
func TestChat_DictationTakesTheRow(t *testing.T) {
	w, sent := dictate(t, &uicompletion.DictationOptions{Transcriptions: &ears{}})

	w.Type(w.Find(messageField), "Entwurf")
	w.Type(w.Find(recorder), "true")
	w.Find(recorder)
	w.FindAll(nagotest.Text("Senden")).None()
	w.PressEnter(w.Find(messageField))
	if len(sent()) != 0 {
		t.Fatal("nothing must be sent while recording")
	}

	w.Type(w.Find(recorder), "false")
	w.Find(nagotest.Text("Senden"))
	if got := draftOf(w); got != "Entwurf" {
		t.Fatalf("unexpected draft: %q", got)
	}
}

// Whatever goes wrong, the draft stays and the user can try again.
func TestChat_DictationFails(t *testing.T) {
	tests := []struct {
		name string
		end  func(w *nagotest.Window, e *ears)
		want string
	}{
		{name: "no speech", end: func(_ *nagotest.Window, e *ears) { e.answer <- heard{text: "  "} }, want: "In der Aufnahme wurde keine Sprache erkannt."},
		{name: "error", end: func(_ *nagotest.Window, e *ears) { e.answer <- heard{err: errors.New("broken")} }},
		{name: "stopped", end: func(w *nagotest.Window, _ *ears) {
			waitForDoubleClick()
			w.Click(w.Find(nagotest.Text("Abbrechen")))
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &ears{answer: make(chan heard)}
			w, _ := dictate(t, &uicompletion.DictationOptions{Transcriptions: e})

			w.Type(w.Find(messageField), "Entwurf")
			w.RecordAudio(w.Find(recorder), sound)
			w.WaitFor(nagotest.Text(transcribingText), 5*time.Second)
			tt.end(w, e)
			w.WaitFor(recorder, 5*time.Second)
			if got := draftOf(w); got != "Entwurf" {
				t.Fatalf("unexpected draft: %q", got)
			}
			if tt.want != "" {
				w.Find(nagotest.Text(tt.want))
			}

			// the hint does not stay, when the user tries again
			go func() { e.answer <- heard{text: "zwei"} }()
			w.RecordAudio(w.Find(recorder), sound)
			w.WaitFor(nagotest.Text("Senden"), 5*time.Second)
			if got := draftOf(w); got != "Entwurf zwei" {
				t.Fatalf("unexpected draft: %q", got)
			}
			if tt.want != "" {
				w.FindAll(nagotest.Text(tt.want)).None()
			}
		})
	}
}

// "Fertig", "Abbrechen" and "Senden" follow each other at the same place, so a double click on one of them hits the
// next one, too. It must neither throw away the text nor send the unfinished draft.
func TestChat_DictationIgnoresTheSecondClick(t *testing.T) {
	e := &ears{answer: make(chan heard)}
	w, sent := dictate(t, &uicompletion.DictationOptions{Transcriptions: e})

	w.Type(w.Find(messageField), "Entwurf")
	w.RecordAudio(w.Find(recorder), sound)
	w.WaitFor(nagotest.Text(transcribingText), 5*time.Second)
	w.Click(w.Find(nagotest.Text("Abbrechen")))
	select {
	case e.answer <- heard{text: "eins"}:
	case <-time.After(5 * time.Second):
		t.Fatal("the second click on \"Fertig\" has thrown away the recording")
	}
	w.WaitFor(recorder, 5*time.Second)
	w.Click(w.Find(nagotest.Text("Senden")))
	if got := draftOf(w); got != "Entwurf eins" || len(sent()) != 0 {
		t.Fatalf("the text must stay in the field, got %q and sent %v", got, sent())
	}

	w.RecordAudio(w.Find(recorder), sound)
	w.WaitFor(nagotest.Text(transcribingText), 5*time.Second)
	waitForDoubleClick()
	w.Click(w.Find(nagotest.Text("Abbrechen")))
	w.WaitFor(recorder, 5*time.Second)
	w.Click(w.Find(nagotest.Text("Senden")))
	if got := draftOf(w); got != "Entwurf eins" || len(sent()) != 0 {
		t.Fatalf("the draft must not be sent, got %q and sent %v", got, sent())
	}

	// the recorder has been discarded, and "Senden" is back
	w.Type(w.Find(recorder), "true")
	w.Type(w.Find(recorder), "false")
	w.Click(w.Find(nagotest.Text("Senden")))
	if len(sent()) != 0 {
		t.Fatalf("the draft must not be sent, got %v", sent())
	}

	waitForDoubleClick()
	w.Click(w.Find(nagotest.Text("Senden")))
	w.WaitFor(richText("ok"), 5*time.Second)
}

// Nobody pays for a text, which nobody gets anymore.
func TestChat_DictationStopsWithTheWindow(t *testing.T) {
	e := &ears{answer: make(chan heard)}
	w, _ := dictate(t, &uicompletion.DictationOptions{Transcriptions: e})
	w.RecordAudio(w.Find(recorder), sound)
	w.WaitFor(nagotest.Text(transcribingText), 5*time.Second)
	w.Close()

	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		e.mutex.Lock()
		stopped := e.stopped
		e.mutex.Unlock()
		if stopped == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the transcription must stop")
		}
	}
}

func TestChat_WithoutDictation(t *testing.T) {
	w, _ := dictate(t, nil)
	w.Find(nagotest.Text("Senden"))
	w.FindAll(recorder).None()
}
