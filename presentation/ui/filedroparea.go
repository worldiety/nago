// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// TFileDropArea is a layout component (File Drop Area).
// It receives the files and folders, which the user drags from the desktop onto its content, see [FileDropArea].
type TFileDropArea struct {
	content  core.View
	options  core.ImportFilesOptions
	label    string
	frame    Frame
	disabled bool
}

// FileDropArea lets the user drop files of the desktop onto the content, which they are imported from, like those of
// [core.Window.ImportFiles]. The ID of the options is required and must be unique within the window. The files always
// belong to the options, which the user has seen at the moment of the drop, even if the area with the same ID has been
// rendered with another target in the meantime, e.g. because the user has opened another folder.
//
// Nobody can drop a file by a keyboard, a screen reader or on a phone. Thus, always offer a button as well, which calls
// [core.Window.ImportFiles] with the same options.
//
// This is not related to [DnDArea], whose items are dragged within the window.
func FileDropArea(content core.View, options core.ImportFilesOptions) TFileDropArea {
	return TFileDropArea{content: content, options: options}
}

// Label is shown over the content, while the user drags files. By default, it is a translated text.
func (c TFileDropArea) Label(label string) TFileDropArea {
	c.label = label
	return c
}

// Disabled lets the browser ignore all files. Those, which are already on their way, are still transferred. This is not
// a protection against a manipulated browser, so the use case still has to check the permission.
func (c TFileDropArea) Disabled(disabled bool) TFileDropArea {
	c.disabled = disabled
	return c
}

// Frame sets the layout frame of the area. The content fills it.
func (c TFileDropArea) Frame(frame Frame) TFileDropArea {
	c.frame = frame
	return c
}

// Render builds and returns the protocol representation of the area.
func (c TFileDropArea) Render(ctx core.RenderContext) core.RenderNode {
	area := &proto.FileDropArea{
		Frame:            c.frame.ora(),
		Id:               proto.Str(c.options.ID),
		Multiple:         proto.Bool(c.options.Multiple),
		Directories:      proto.Bool(c.options.Directories),
		AllowedMimeTypes: proto.NewStrings(c.options.AllowedMimeTypes),
		Label:            proto.Str(c.label),
	}

	if c.content != nil {
		area.Content = c.content.Render(ctx)
	}

	if !c.disabled {
		scope, revision := core.AcceptRevision(ctx.Window(), c.options)
		area.ScopeID = proto.Str(scope)
		area.Revision = revision
		area.MaxBytes = proto.Uint(c.options.Limit())
	}

	return area
}
