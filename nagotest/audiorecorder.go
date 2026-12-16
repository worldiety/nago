// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest

import (
	"time"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// RecordAudio records with the single selected [ui.AudioRecorder], like a user who starts and finishes a recording.
// What the recorder receives is the given file, e.g. of [File], it does not need to be a sound. The window settles
// afterward.
//
// To look at the view while the user still records, use [Window.Type] with "true", which is what the frontend sends
// when the recorder starts, and with "false" to discard the recording.
func (w *Window) RecordAudio(s Selection, recording core.File) {
	w.t.Helper()

	start := time.Now()
	rec, ok := s.Node().Component.(*proto.AudioRecorder)
	if !ok {
		w.t.Fatalf("nagotest: %s: %T is not an audio recorder", s.matcher, s.Node().Component)
	}

	w.Type(s, "true")
	w.Upload(string(rec.Id), recording)

	// like the frontend, also if the view has replaced the recorder meanwhile
	w.dispatch(&proto.UpdateStateValueRequested{StatePointer: rec.InputValue, Value: "false", RID: w.nextRID()})
	w.Settle()
	w.observe("record-audio", s.matcher.desc, start)
}
