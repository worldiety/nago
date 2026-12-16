// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"fmt"
	"slices"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/web/vuejs"
)

// note is a recording together with the time it arrived.
type note struct {
	at   time.Time
	file core.File
	size int64
}

func main() {
	application.Configure(func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.tutorial_124")
		cfg.Serve(vuejs.Dist())

		cfg.RootView(".", func(wnd core.Window) core.View {
			recording := core.AutoState[bool](wnd)
			notes := core.AutoState[[]note](wnd)

			// called with each finished recording, which is a WAV file and held in memory
			onRecorded := func(f core.File) {
				size, _ := f.Size()
				notes.Set(append(slices.Clone(notes.Get()), note{at: time.Now(), file: f, size: size}))
			}

			return ui.VStack(
				ui.Text("Voice notes").Font(ui.TitleLarge),
				ui.HStack(
					// the state tells, whether the recorder is active, so that it gets the place of the text
					ui.If(!recording.Get(), ui.Text("Record a note of up to 30 seconds")),
					ui.If(!recording.Get(), ui.Spacer()),
					ui.AudioRecorder(recording, onRecorded).
						MaxDuration(30*time.Second).
						AccessibilityLabel("Record a note").
						Frame(ui.Frame{Width: ui.Auto}),
				).Gap(ui.L8).FullWidth(),
				ui.VStack(
					ui.ForEach(notes.Get(), func(n note) core.View {
						name := n.at.Format("15-04-05") + ".wav"
						return ui.HStack(
							ui.Text(fmt.Sprintf("%s, %d KB", n.at.Format(time.TimeOnly), n.size/1024)),
							ui.Spacer(),
							ui.TertiaryButton(func() {
								wnd.ExportFiles(core.ExportFilesOptions{ID: name, Files: []core.File{renamed{n.file, name}}})
							}).PreIcon(icons.Download).AccessibilityLabel("Download "+name),
						).FullWidth()
					})...,
				).Gap(ui.L8).FullWidth(),
			).Gap(ui.L16).Alignment(ui.Leading).Padding(ui.Padding{}.All(ui.L16)).Frame(ui.Frame{MaxWidth: ui.L480}.FullWidth())
		})
	}).Run()
}

// renamed is a file with another name, because each recording has the same one.
type renamed struct {
	core.File
	name string
}

func (f renamed) Name() string { return f.name }
