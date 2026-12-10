// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package alert_test

import (
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui/alert"
)

// TestBannerKeepsLineBreaks shows a message with line breaks unchanged in a text, which keeps them and still wraps
// long lines, for each intent; the title stays a normal text.
func TestBannerKeepsLineBreaks(t *testing.T) {
	const message = "Zeile 1\nZeile 2\n\n  eingerückt"
	for _, intent := range []alert.Intent{alert.IntentOk, alert.IntentWarning, alert.IntentSuccess, alert.IntentError} {
		app := nagotest.New(t, func(cfg *application.Configurator) {
			cfg.SetApplicationID("de.worldiety.nago.ui.banner.lines")
			cfg.RootView("page", func(wnd core.Window) core.View {
				return alert.Banner("Hinweis", message).Intent(intent)
			})
		})
		w := app.Open(t, nil, "page")

		msg := w.Find(nagotest.Text(message)).Node().Component.(*proto.TextView)
		if msg.WhiteSpace != proto.WhiteSpacePreWrap {
			t.Errorf("intent %v: the message has the white space %v, want pre-wrap", intent, msg.WhiteSpace)
		}
		if title := w.Find(nagotest.Text("HINWEIS")).Node().Component.(*proto.TextView); title.WhiteSpace != proto.WhiteSpaceNormal {
			t.Errorf("intent %v: the title has the white space %v", intent, title.WhiteSpace)
		}
	}
}
