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
	"go.wdy.de/nago/presentation/ui/program"
	"go.wdy.de/nago/presentation/ui/threejs"
)

// The sources of the program, which runs in the browser.
//
//go:embed programs/knot
var knotSources embed.FS

// the bundle is translated once, when the demo is shown first
var knotBundle = sync.OnceValue(func() *gostrict.Bundle {
	return program.MustCompileFS(knotSources, "programs/knot")
})

func init() {
	app.Register("threejs", func(wnd core.Window) core.View {
		return threejs.ThreeJS("knot", knotBundle()).
			Init("Init", 1.0).
			Animate("Frame").
			Resize("Resize").
			Antialias(true).
			Frame(Frame{Width: L560, Height: L320})
	})
}
