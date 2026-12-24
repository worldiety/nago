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
// The ID is required and replaces the former options with the same ID. The files are accepted as long as the component
// is rendered, and only from the session which owns the window. Afterward, the options are forgotten within two minutes,
// or earlier, if the window is rendered often. A file, which has been announced before a rendering, still belongs to the
// options at that moment. A window without a frontend returns an empty scope.
//
// Use [AcceptRevision], if it depends on what the user sees, where the files belong to.
func AcceptFiles(wnd Window, options ImportFilesOptions) proto.ScopeID {
	scope, _ := AcceptRevision(wnd, options)
	return scope
}

// AcceptRevision is like [AcceptFiles], but also returns the revision of these options. The frontend part of the
// component has to send it with the files, when the user has selected them. Then they belong to exactly these options,
// even if other ones with the same ID have been rendered in the meantime. Files with a revision, which the window does
// not know anymore, are refused instead of being received by the latest options.
func AcceptRevision(wnd Window, options ImportFilesOptions) (scope proto.ScopeID, revision proto.Uint) {
	if options.ID == "" {
		panic("ID is required")
	}

	options = options.check()

	w, ok := wnd.(*scopeWindow)
	if !ok {
		slog.Error("AcceptFiles: invalid window type", "wnd", fmt.Sprintf("%T", wnd))
		return "", 0
	}

	if w.destroyed.Load() {
		return "", 0
	}

	return w.parent.id, proto.Uint(w.parent.putRenderedImport(options))
}
