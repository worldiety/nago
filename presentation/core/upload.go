// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"fmt"
	"log/slog"

	"go.wdy.de/nago/presentation/proto"
)

// AcceptFiles lets the frontend upload files for the given options without asking the user for them, unlike
// [Window.ImportFiles]. It is meant for a component, whose frontend part creates the files itself, e.g. a recording
// of the microphone: the component accepts them each time it renders, so that the newest OnCompletion receives them,
// and hands the ID and the returned scope over to its frontend part.
//
// The ID is required and replaces the former options with the same ID. The files are accepted as long as the window
// lives, and only from the session which owns it. A file, which has been announced before a rendering, still belongs to
// the options at that moment. A window without a frontend returns an empty scope.
func AcceptFiles(wnd Window, options ImportFilesOptions) proto.ScopeID {
	if options.ID == "" {
		panic("ID is required")
	}

	options = options.check()

	w, ok := wnd.(*scopeWindow)
	if !ok {
		slog.Error("AcceptFiles: invalid window type", "wnd", fmt.Sprintf("%T", wnd))
		return ""
	}

	if w.destroyed.Load() {
		return ""
	}

	w.parent.putImportFiles(options)

	return w.parent.id
}
