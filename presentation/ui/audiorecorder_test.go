// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui_test

import (
	"fmt"
	"io"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

func TestAudioRecorder(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.ui.audiorecordertest")
		cfg.RootView("record", func(wnd core.Window) core.View {
			recording := core.AutoState[bool](wnd)
			received := core.AutoState[core.File](wnd)

			label := "nothing"
			if f := received.Get(); f != nil {
				r, err := f.Open()
				if err != nil {
					t.Error(err)
				}
				buf, _ := io.ReadAll(r)
				mimeType, _ := f.MimeType()
				label = fmt.Sprintf("%s %s %s", f.Name(), mimeType, buf)
			}

			return ui.VStack(
				ui.Text(fmt.Sprintf("active: %v", recording.Get())),
				ui.Text("received: "+label),
				ui.AudioRecorder(recording, func(f core.File) { received.Set(f) }).MaxDuration(90*time.Second),
			)
		})
	})

	w := app.Open(t, user.SU(), "record")
	recorder := nagotest.Type[*proto.AudioRecorder]()
	rec := w.Find(recorder).Node().Component.(*proto.AudioRecorder)
	if rec.Id == "" || rec.ScopeID != proto.Str(w.ScopeID()) || rec.MaxDuration != 90 {
		t.Fatalf("unexpected recorder: %+v", rec)
	}

	// the user changes their mind
	w.Type(w.Find(recorder), "true")
	w.Find(nagotest.Text("active: true"))
	w.Type(w.Find(recorder), "false")
	w.Find(nagotest.Text("active: false"))
	w.Find(nagotest.Text("received: nothing"))

	w.RecordAudio(w.Find(recorder), nagotest.File("recording.wav", []byte("hello")))
	w.Find(nagotest.Text("active: false"))
	w.Find(nagotest.Text("received: recording.wav audio/wav hello"))

	// the recorder can be used again
	w.RecordAudio(w.Find(recorder), nagotest.File("recording.wav", []byte("world")))
	w.Find(nagotest.Text("received: recording.wav audio/wav world"))
}

func TestAudioRecorder_MaxDuration(t *testing.T) {
	tests := []struct {
		max  time.Duration
		want proto.DurationSec
	}{
		{max: 0, want: 300},
		{max: -time.Second, want: 300},
		{max: time.Millisecond, want: 1},
		{max: 1700 * time.Millisecond, want: 2},
		{max: time.Hour, want: 3600},
	}

	for _, tt := range tests {
		t.Run(tt.max.String(), func(t *testing.T) {
			app := nagotest.New(t, func(cfg *application.Configurator) {
				cfg.SetApplicationID("de.worldiety.ui.audiorecordermaxtest")
				cfg.RootView("record", func(wnd core.Window) core.View {
					return ui.AudioRecorder(core.AutoState[bool](wnd), nil).MaxDuration(tt.max)
				})
			})

			w := app.Open(t, user.SU(), "record")
			rec := w.Find(nagotest.Type[*proto.AudioRecorder]()).Node().Component.(*proto.AudioRecorder)
			if rec.MaxDuration != tt.want {
				t.Fatalf("got %v, want %v", rec.MaxDuration, tt.want)
			}
		})
	}
}
