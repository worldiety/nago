// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"embed"
	"sync"

	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/pkg/gostrict"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/canvas2"
	"go.wdy.de/nago/presentation/ui/program"
)

// The sources of the program, which runs in the browser.
//
//go:embed programs/wave
var waveSources embed.FS

// the bundle is translated once, when the demo is shown first
var waveBundle = sync.OnceValue(func() *gostrict.Bundle {
	return program.MustCompileFS(waveSources, "programs/wave")
})

func init() {
	app.Register("canvas2", func(wnd core.Window) core.View {
		return canvas2.Canvas("wave", waveBundle()).
			Init("Init", uint32(0x1a73e8ff)).
			Animate("Frame").
			Resize("Resize").
			Frame(Frame{Width: L560, Height: L200})
	})
}
