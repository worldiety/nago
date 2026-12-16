// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/xsync"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
)

// DictationOptions let the user speak a message instead of typing it, see [ChatOptions.Dictation].
type DictationOptions struct {
	// Transcriptions turns the recordings into text. Required. It does not need to belong to the provider of the
	// chat, see [go.wdy.de/nago/application/ai/provider.TranscriptionsOf].
	Transcriptions transcription.Transcriptions

	// Model is one of the models of the Transcriptions. Empty selects their default.
	Model model.ID

	// Language is what the users speak, e.g. de. Empty takes the locale of the window, and und lets the model detect
	// it, see [transcription.Options.Language].
	Language string

	// Keywords are names and terms, which the users say and which the model shall spell like this. Optional.
	Keywords []string

	// MaxDuration is the longest recording. Zero applies [ui.DefaultAudioDuration].
	MaxDuration time.Duration
}

// doubleClickTime is how long a button ignores clicks, after it has taken the place of another one, see
// [dictation.unlessDoubleClick].
const doubleClickTime = 500 * time.Millisecond

// dictation is the microphone of a chat. The text of a recording is appended to the input field, so that the user
// checks it before sending. The recording itself is kept only until its text is known.
type dictation struct {
	wnd  core.Window
	opts DictationOptions
	// recording tells, whether the recorder is active and takes the row of the buttons
	recording *core.State[bool]
	// cancel aborts the transcription, nil if there is none
	cancel *core.State[context.CancelFunc]
	// finished counts the transcriptions, each of which gives the focus back to the input field
	finished *core.State[int]
	// switched is when the buttons have changed the last time
	switched *core.State[time.Time]

	prompt *core.State[string]
	notice *core.State[turnNotice]
	fail   func(error)
}

// newDictation allocates the states of the microphone also without options, so that the order of the automatic states
// of a chat does not depend on them.
func newDictation(wnd core.Window, opts *DictationOptions, prompt *core.State[string], notice *core.State[turnNotice], fail func(error)) *dictation {
	d := &dictation{
		wnd:       wnd,
		recording: core.AutoState[bool](wnd),
		cancel:    core.AutoState[context.CancelFunc](wnd),
		finished:  core.AutoState[int](wnd),
		switched:  core.AutoState[time.Time](wnd),
		prompt:    prompt,
		notice:    notice,
		fail:      fail,
	}

	if opts == nil || opts.Transcriptions == nil {
		return nil
	}

	d.opts = *opts
	d.recording.Observe(func(active bool) {
		d.switched.Set(time.Now())
		if active {
			// what went wrong before does not matter anymore
			d.notice.Set(turnNotice{})
		}
	})
	if n := d.finished.Get(); n > 0 {
		core.OnAppear(wnd, fmt.Sprintf("%s-focus-%d", d.recording.ID(), n), func(context.Context) {
			// posted, because the field accepts the focus only after this rendering
			wnd.Post(func() { wnd.RequestFocus(d.inputID()) })
		})
	}

	return d
}

// transcribing tells, whether a recording is turned into text right now.
func (d *dictation) transcribing() bool {
	return d != nil && d.cancel.Get() != nil
}

// active tells, whether the user dictates or waits for the text, thus nothing can be sent.
func (d *dictation) active() bool {
	return d != nil && (d.recording.Get() || d.transcribing())
}

// unlessDoubleClick protects the action of a button, which takes the place of another one: "Fertig", "Abbrechen" and
// "Senden" are all at the end of the row. Without it, the second click of a double click on "Fertig" throws away the
// text, and on "Abbrechen" it sends the unfinished draft.
func (d *dictation) unlessDoubleClick(action func()) func() {
	if d == nil {
		return action
	}

	return func() {
		if time.Since(d.switched.Get()) >= doubleClickTime {
			action()
		}
	}
}

// inputID is the id of the input field, which gets the focus back.
func (d *dictation) inputID() string {
	if d == nil {
		return ""
	}

	return "dictation-input-" + d.recording.ID()
}

// view is the button with the microphone, or what replaces the row of the buttons meanwhile.
func (d *dictation) view(disabled bool) core.View {
	if d == nil {
		return nil
	}

	if cancel := d.cancel.Get(); cancel != nil {
		return ui.HStack(
			busyLine("… Sprache wird in Text umgewandelt"),
			ui.Spacer(),
			ui.SecondaryButton(d.unlessDoubleClick(cancel)).PreIcon(icons.Close).Title("Abbrechen").Key("cancel-dictation", d.recording.ID()),
		).Gap(ui.L8).FullWidth().Alignment(ui.Center)
	}

	return ui.AudioRecorder(d.recording, d.transcribe).
		MaxDuration(d.opts.MaxDuration).
		Disabled(disabled).
		AccessibilityLabel("Nachricht diktieren")
}

// transcribe turns the recording into text in the background and appends it to the input field.
func (d *dictation) transcribe(recording core.File) {
	if d.transcribing() {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	// nobody waits for the text anymore, when the window is gone
	removeObserver := d.wnd.AddDestroyObserver(cancel, core.DestroyOnClose)

	d.recording.Set(false)
	d.switched.Set(time.Now())
	d.cancel.Set(cancel)
	d.notice.Set(turnNotice{})

	mimeType, _ := recording.MimeType()
	language := d.opts.Language
	if language == "" {
		language = d.wnd.Locale().String()
	}

	subject := d.wnd.Subject()
	var res transcription.Result
	xsync.Go(func() error {
		var err error
		res, err = d.opts.Transcriptions.Transcribe(ctx, subject, transcription.Options{
			Model:    d.opts.Model,
			Audio:    transcription.Audio{Name: recording.Name(), MimeType: file.Type(mimeType), Open: recording.Open},
			Language: language,
			Keywords: d.opts.Keywords,
		})

		return err
	}, func(err error) {
		d.wnd.Post(func() {
			stopped := ctx.Err() != nil
			removeObserver()
			cancel()
			d.cancel.Set(nil)
			d.switched.Set(time.Now())
			d.finished.Set(d.finished.Get() + 1)

			switch {
			case stopped || errors.Is(err, context.Canceled):
				// the user does not want the text anymore
			case err != nil:
				d.fail(dictationError(err))
			case strings.TrimSpace(res.Text) == "":
				d.notice.Set(turnNotice{Title: "Nichts verstanden", Message: "In der Aufnahme wurde keine Sprache erkannt."})
			default:
				slog.Info("uicompletion dictation usage",
					slog.String("model", string(res.Model)),
					slog.Duration("audio", res.Usage.Audio),
					slog.Int("input_tokens", res.Usage.InputTokens),
					slog.Int("output_tokens", res.Usage.OutputTokens),
				)
				d.prompt.Set(appendDictation(d.prompt.Get(), res.Text))
			}
		})
	})
}

// dictationError tells the user what failed, because the message of a provider alone does not.
func dictationError(err error) error {
	var localized std.LocalizedError
	if errors.As(err, &localized) {
		return err
	}

	return fmt.Errorf("cannot turn the speech into text: %w", err)
}

// appendDictation continues the draft with the spoken text.
func appendDictation(draft, text string) string {
	text = strings.TrimSpace(text)
	if last, _ := utf8.DecodeLastRuneInString(draft); draft == "" || unicode.IsSpace(last) {
		return draft + text
	}

	return draft + " " + text
}
