// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/filepreview"
)

// attachments reads the files of a conversation: those of the provider of the chat, of which the AI management keeps
// a copy, see the localfiles package, because a provider like Anthropic keeps an uploaded file to itself.
type attachments struct {
	files    provider.Files // nil, if the provider has no files
	provider provider.ID
}

// attachmentsOf returns the files of the provider of a chat, which a restored conversation may reference, even if
// the chat takes no uploads.
func attachmentsOf(prov provider.Provider) attachments {
	a := attachments{provider: prov.Identity()}
	if optFiles := prov.Files(); optFiles.IsSome() {
		a.files = optFiles.Unwrap()
	}

	return a
}

// mediaView shows an image or a document of a message: a picture or a chip, which opens its preview and download, see
// [filepreview.Thumbnail]. A file of another provider, or one whose content is not available anymore, e.g. uploaded
// before the AI management kept copies, shows only its name. id must be unique in the window.
func (a attachments) mediaView(wnd core.Window, id string, m completion.Media) core.View {
	name := attachmentName(m.Name, m.MimeType)
	if wnd == nil {
		return nameChip(name)
	}

	switch {
	case len(m.Source.Data) > 0:
		data := m.Source.Data
		return filepreview.Thumbnail(wnd, filepreview.File{
			ID:       id + "-inline",
			Name:     name,
			MimeType: string(m.MimeType),
			Open: func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(data)), nil
			},
		})

	case m.Source.FileID.IsSome() && a.files != nil && (m.Source.Provider == "" || m.Source.Provider == string(a.provider)):
		fid := m.Source.FileID.Unwrap()
		files := a.files
		subject := wnd.Subject()
		open := func() (io.ReadCloser, error) {
			optReader, err := files.Get(subject, fid)
			if err != nil {
				return nil, err
			}

			if optReader.IsNone() {
				return nil, fmt.Errorf("file %s: %w", fid, os.ErrNotExist)
			}

			return optReader.Unwrap(), nil
		}

		// whether the content can be read is asked once in the background, because a file without a copy is
		// asked of the provider
		key := id + "-" + string(fid)
		available := core.StateOf[bool](wnd, key+"-available").AsyncInit(func() bool {
			r, err := open()
			if err != nil {
				return false
			}

			_ = r.Close()
			return true
		})

		if available.Get() {
			return filepreview.Thumbnail(wnd, filepreview.File{
				ID:       key,
				Name:     name,
				MimeType: string(m.MimeType),
				Open:     open,
			})
		}
	}

	return nameChip(name)
}

// textAttachmentView shows the file, for which a text stands in, see [completion.Text.Attachment]: an SVG as a
// picture, any other file as a chip, which opens its preview and download. A cut file, which the text holds only the
// beginning of, is shown as text. id must be unique in the window.
func textAttachmentView(wnd core.Window, id string, t completion.Text) core.View {
	a := t.Attachment
	content, ok := a.Content(t.Text)
	if !ok || wnd == nil {
		return nameChip(a.Name)
	}

	mimeType := string(a.MimeType)
	if a.Truncated {
		mimeType = "text/plain"
	}

	return filepreview.Thumbnail(wnd, filepreview.File{
		ID:       id + "-text",
		Name:     a.Name,
		MimeType: mimeType,
		Open: func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(content)), nil
		},
	})
}

// nameChip shows only the name of a file, whose content is not available.
func nameChip(name string) core.View {
	return ui.Text("📎 " + name).Font(ui.Small)
}

// attachmentName returns the name of a file, or a generic one with the extension of its type.
func attachmentName(name string, t file.Type) string {
	if name != "" {
		return name
	}

	return "Anhang" + t.Ext()
}
