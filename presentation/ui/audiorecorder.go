// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"io"
	"log/slog"
	"time"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// DefaultAudioDuration is the longest recording of an [AudioRecorder], unless it sets its own with
// [TAudioRecorder.MaxDuration]. It takes a bit less than 10 MB.
const DefaultAudioDuration = 5 * time.Minute

const (
	// audioBytesPerSecond is the size of the recordings: 16 kHz with 16 bit and a single channel.
	audioBytesPerSecond = 16_000 * 2
	// audioHeaderBytes is more than the header of a WAV file needs.
	audioHeaderBytes = 1024
)

// TAudioRecorder is a basic component (Audio Recorder).
// It is a button, which records the microphone of the user, e.g. to dictate a text. While it records, it shows the
// elapsed time and the level instead, together with the buttons to discard or to finish the recording.
type TAudioRecorder struct {
	recording          *core.State[bool]
	onRecorded         func(recording core.File)
	maxDuration        time.Duration
	disabled           bool
	accessibilityLabel string
	frame              Frame
}

// AudioRecorder creates a recorder. The state tells, whether the recorder is active, e.g. to give it the place of
// other buttons meanwhile: from the click of the user until the recording has arrived or has been discarded, also while
// the browser asks for the permission or while the recorder shows, why it failed. It only reports, setting it does not
// start or stop a recording. It identifies the recorder as well, thus each one needs its own. The recording goes on,
// if the recorder moves to another place of the view with the same state.
//
// onRecorded is called on the event loop of the window with each recording, which the user finishes, or which reaches
// the [TAudioRecorder.MaxDuration]. It is a WAV file with 16 kHz, 16 bit and a single channel, which is held in memory
// and may be kept. Nothing leaves the browser, if the user discards the recording instead.
//
// A browser gives access to the microphone only for a page via HTTPS or from localhost, and only if the user allows
// it. The recorder itself tells the user, why it cannot record, also if a muted microphone has delivered no sound at all.
func AudioRecorder(recording *core.State[bool], onRecorded func(recording core.File)) TAudioRecorder {
	return TAudioRecorder{
		recording:   recording,
		onRecorded:  onRecorded,
		maxDuration: DefaultAudioDuration,
	}
}

// MaxDuration limits the recording, which is finished by itself then. Each minute takes a bit less than 2 MB. Zero or
// less applies the [DefaultAudioDuration].
func (c TAudioRecorder) MaxDuration(d time.Duration) TAudioRecorder {
	if d <= 0 {
		d = DefaultAudioDuration
	}

	// the protocol knows only whole seconds, and zero of them would be no limit
	c.maxDuration = max(d.Round(time.Second), time.Second)
	return c
}

// Disabled keeps the user from starting a recording. A running one can still be finished or discarded.
func (c TAudioRecorder) Disabled(disabled bool) TAudioRecorder {
	c.disabled = disabled
	return c
}

// AccessibilityLabel names the button, which starts the recording, for screen readers and as its tooltip. By default,
// it is a translated text.
func (c TAudioRecorder) AccessibilityLabel(label string) TAudioRecorder {
	c.accessibilityLabel = label
	return c
}

// Frame sets the layout frame of the recorder.
func (c TAudioRecorder) Frame(frame Frame) TAudioRecorder {
	c.frame = frame
	return c
}

// Render builds and returns the protocol representation of the recorder.
func (c TAudioRecorder) Render(ctx core.RenderContext) core.RenderNode {
	wnd := ctx.Window()
	id := "audio-" + c.recording.ID()
	onRecorded := c.onRecorded

	scope := core.AcceptFiles(wnd, core.ImportFilesOptions{
		ID:       id,
		MaxBytes: int64(c.maxDuration.Seconds()+1)*audioBytesPerSecond + audioHeaderBytes,
		OnCompletion: func(files []core.File) {
			for _, f := range files {
				// the uploaded file is only valid until this function returns
				rec, err := readRecording(f)
				if err != nil {
					slog.Error("cannot read the recording", "err", err.Error())
					return
				}

				wnd.Post(func() {
					if onRecorded != nil {
						onRecorded(rec)
					}
				})
			}
		},
	})

	return &proto.AudioRecorder{
		Id:                 proto.Str(id),
		ScopeID:            proto.Str(scope),
		InputValue:         c.recording.Ptr(),
		Value:              proto.Bool(c.recording.Get()),
		MaxDuration:        proto.DurationSec(c.maxDuration.Seconds()),
		Disabled:           proto.Bool(c.disabled),
		AccessibilityLabel: proto.Str(c.accessibilityLabel),
		Frame:              c.frame.ora(),
	}
}

func readRecording(f core.File) (core.MemFile, error) {
	r, err := f.Open()
	if err != nil {
		return core.MemFile{}, err
	}

	defer func() { _ = r.Close() }()

	buf, err := io.ReadAll(r)
	if err != nil {
		return core.MemFile{}, err
	}

	return core.MemFile{Filename: f.Name(), MimeTypeHint: "audio/wav", Bytes: buf}, nil
}
