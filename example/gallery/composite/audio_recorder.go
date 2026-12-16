// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"fmt"
	"strings"
	"time"

	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
)

func init() {
	app.Register("audio-recorder", func(wnd core.Window) core.View {
		recording := core.AutoState[bool](wnd)
		recordings := core.AutoState[[]string](wnd)

		return VStack(
			AudioRecorder(recording, func(f core.File) {
				size, _ := f.Size()
				recordings.Set(append(recordings.Get(), fmt.Sprintf("%s: %d KB", f.Name(), size/1024)))
			}).
				MaxDuration(time.Minute).
				AccessibilityLabel("Record a note").
				Frame(Frame{}.FullWidth()),
			Text("Received: "+strings.Join(recordings.Get(), ", ")),
		).Gap(L16).Alignment(Leading).Frame(Frame{Width: L400})
	})
}
