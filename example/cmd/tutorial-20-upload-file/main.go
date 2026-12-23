// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"fmt"
	"io"
	"slices"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/web/vuejs"
)

func main() {
	application.Configure(func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.tutorial")
		cfg.Serve(vuejs.Dist())

		cfg.RootView(".", func(wnd core.Window) core.View {
			// The files are stored temporarily by the server. See the drive tutorial for files and folders of any size.
			options := core.ImportFilesOptions{
				ID:       "files",
				Multiple: true,
				OnCompletion: func(files []core.File) {
					for _, file := range files {
						if err := receive(file); err != nil {
							alert.ShowBannerError(wnd, err)
							return
						}

						alert.ShowBannerMessage(wnd, alert.Message{
							Title:   "Uploaded",
							Message: file.Name(),
							Intent:  alert.IntentOk,
						})
					}
				},
			}

			// the user either drops the files anywhere or picks them
			return FileDropArea(VStack(
				alert.BannerMessages(wnd),
				PrimaryButton(func() { wnd.ImportFiles(options) }).Title("Select Files"),
			).Append(
				slices.Collect(func(yield func(core.View) bool) {
					for i := range 50 {
						yield(Text(fmt.Sprintf("Line %d", i)))
					}
				})...,
			).FullWidth(), options).Frame(Frame{}.MatchScreen())
		})
	}).Run()
}

func receive(file core.File) error {
	r, err := file.Open()
	if err != nil {
		return err
	}
	defer r.Close()

	n, err := io.Copy(io.Discard, r)
	fmt.Println(file.Name(), n)
	return err
}
