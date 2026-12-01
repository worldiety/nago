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
	"go.wdy.de/nago/presentation/ui/colorpicker"
)

func init() {
	app.Register("color-picker", func(wnd core.Window) core.View {
		color := core.AutoState[Color](wnd).Init(func() Color { return "#1a73e8" })

		return colorpicker.Picker("Accent color", color.Get()).
			InputValue(color).
			SupportingText("Drag in the area or type a value").
			Frame(Frame{Width: L480})
	})
}
