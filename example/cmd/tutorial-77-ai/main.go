// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application"
	cfgai "go.wdy.de/nago/application/ai/cfg"
	_ "go.wdy.de/nago/application/ai/provider/anthropic"
	_ "go.wdy.de/nago/application/ai/provider/azureopenai"
	_ "go.wdy.de/nago/application/ai/provider/gollama"
	_ "go.wdy.de/nago/application/ai/provider/ollama"
	_ "go.wdy.de/nago/application/ai/provider/openai"
	"go.wdy.de/nago/application/drive"
	cfgdrive "go.wdy.de/nago/application/drive/cfg"
	uidrive "go.wdy.de/nago/application/drive/ui"
	"go.wdy.de/nago/application/group"
	cfginspector "go.wdy.de/nago/application/inspector/cfg"
	cfglocalization "go.wdy.de/nago/application/localization/cfg"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/web/vuejs"
)

func main() {
	application.Configure(func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.tutorial_77")
		cfg.Serve(vuejs.Dist())

		option.MustZero(cfg.StandardSystems())
		option.Must(option.Must(cfg.UserManagement()).UseCases.EnableBootstrapAdmin(time.Now().Add(time.Hour), "%6UbRsCuM8N$auy"))
		cfg.SetDecorator(cfg.NewScaffold().
			MenuEntry().Title("home").Forward(".").Private().
			MenuEntry().Title("drive").Forward("drive").Private().
			MenuEntry().Title("stateless").Forward("stateless").Private().
			MenuEntry().Title("agentic").Forward("agentic").Private().
			MenuEntry().Title("fileupload").Forward("fileupload").Private().
			MenuEntry().Title("drivetools").Forward("drivetools").Private().
			MenuEntry().Title("session").Forward("session").Private().
			MenuEntry().Title("button").Forward("button").Private().
			Decorator())
		option.Must(cfginspector.Enable(cfg))
		option.Must(cfglocalization.Enable(cfg))
		drives := option.Must(cfgdrive.Enable(cfg))

		cfg.NoFooter(".")

		modAi := option.Must(cfgai.Enable(cfg))

		groups := option.Must(cfg.GroupManagement())
		gid := option.Must(groups.UseCases.Upsert(user.SU(), group.Group{
			Name: "Meine Gruppe",
		}))

		option.Must(drives.UseCases.OpenDrive(user.SU(), drive.OpenDriveOptions{
			Create:    true,
			Mode:      drive.GroupWrite | drive.GroupRead, //| drive.OtherWrite | drive.OtherRead,
			Group:     gid,
			Namespace: drive.NamespaceGlobal,
		}))

		cfg.RootViewWithDecoration(".", func(wnd core.Window) core.View {
			return sessionChat(wnd, modAi.UseCases, modAi.SessionUseCases)
		})
		cfg.RootViewWithDecoration("drive", func(wnd core.Window) core.View {
			return uidrive.PageDrive(wnd, drives.UseCases)
		})

		cfg.RootViewWithDecoration("stateless", func(wnd core.Window) core.View {
			return statelessChat(wnd, modAi.UseCases)
		})

		cfg.RootViewWithDecoration("agentic", func(wnd core.Window) core.View {
			return agenticChat(wnd, modAi.UseCases, modAi.SessionUseCases)
		})

		cfg.RootViewWithDecoration("fileupload", func(wnd core.Window) core.View {
			return fileUploadChat(wnd, modAi.UseCases)
		})

		cfg.RootViewWithDecoration("drivetools", func(wnd core.Window) core.View {
			return driveToolsChat(wnd, modAi.UseCases, modAi.SessionUseCases, drives.UseCases)
		})

		cfg.RootViewWithDecoration("session", func(wnd core.Window) core.View {
			return sessionChat(wnd, modAi.UseCases, modAi.SessionUseCases)
		})

		cfg.RootViewWithDecoration("button", func(wnd core.Window) core.View {
			return buttonOverlayPage(wnd, modAi.UseCases, modAi.SessionUseCases)
		})

	}).Run()
}
