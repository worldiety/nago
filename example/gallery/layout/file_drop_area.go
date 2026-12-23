// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"context"
	"io"
	"log/slog"

	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
)

func init() {
	app.Register("file-drop-area", func(wnd core.Window) core.View {
		options := core.ImportFilesOptions{
			ID:       "invoices",
			Multiple: true,
			OnSelect: core.ReceiveStreams(func(ctx context.Context, file core.SelectedFile, r io.Reader) error {
				// e.g. store it with a use case
				n, err := io.Copy(io.Discard, r)
				slog.Info("received", "file", file.Path, "bytes", n)
				return err
			}),
		}

		return FileDropArea(
			VStack(
				Text("Invoices").Font(Title),
				Text("Drop your invoices here or use the button."),
				SecondaryButton(func() { wnd.ImportFiles(options) }).Title("Select files"),
			).Gap(L16).Frame(Frame{Height: L200}.FullWidth()).Border(Border{}.Radius(L12).Width(L1).Color(ColorLine)),
			options,
		).Label("Drop to upload the invoices").Frame(Frame{Width: L480})
	})
}
