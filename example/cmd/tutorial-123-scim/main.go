// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Command tutorial-123-scim lets an external directory like Microsoft Entra ID provision the accounts and groups by
// SCIM 2.0. Log in as the bootstrap admin and open the card "Verzeichnisabgleich (SCIM)" in the admin center: it
// shows the tenant URL, creates the token for the directory and lists the provisioned accounts and groups.
//
// The directory must reach the instance over https, thus a local run is only useful with a tunnel or for manual
// requests, e.g.
//
//	curl -H "Authorization: Bearer <token>" http://localhost:3000/scim/v2/Users
package main

import (
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application"
	cfgscim "go.wdy.de/nago/application/scim/cfg"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/web/vuejs"
)

func main() {
	application.Configure(func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.tutorial.scim")
		cfg.Serve(vuejs.Dist())
		cfg.SetName("Tutorial")

		cfg.SetDecorator(cfg.NewScaffold().Decorator())
		option.MustZero(cfg.StandardSystems())
		std.Must(std.Must(cfg.UserManagement()).UseCases.EnableBootstrapAdmin(time.Now().Add(time.Hour), "%6UbRsCuM8N$auy"))

		// the endpoints are served below scim/v2, see cfgscim.Options.BasePath
		std.Must(cfgscim.Enable(cfg, cfgscim.Options{}))

		cfg.RootViewWithDecoration(".", func(wnd core.Window) core.View {
			return ui.VStack(
				ui.Text("Hallo " + wnd.Subject().Name()),
			).Frame(ui.Frame{}.MatchScreen())
		})
	}).Run()
}
