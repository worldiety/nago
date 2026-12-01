// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
)

func init() {
	app.Register("time-field", func(wnd core.Window) core.View {
		start := core.AutoState[string](wnd).Init(func() string { return "08:30" })
		end := core.AutoState[string](wnd).Init(func() string { return "17:75" })

		return VStack(
			TimeField("Start", start).
				SupportingText("e.g. 8:30, 8.30 or 0830").
				Frame(Frame{Width: L320}),
			TimeField("End", end).
				Frame(Frame{Width: L320}),
		).Alignment(Leading).Gap(L16)
	})
}
