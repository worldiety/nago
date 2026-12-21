// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package filepreview shows files: a small picture of an image or a chip with the name of any other file, and a
// full screen preview with a download, which a click on either opens. The drive and the chat of the AI use it.
//
// The preview never embeds the content of a file into the page. An image, a video or a PDF is loaded from an address,
// either the one of the file, see [File.URI], or a link of the window, which delivers the file only to the session
// and the user of the window. An SVG is therefore shown as an isolated image, which runs no
// script.
package filepreview

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"path/filepath"
	"unicode/utf8"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/markdown"
	"go.wdy.de/nago/presentation/ui/video"
)

// maxTextBytes is the size of the largest text or markdown file, which a preview loads into memory and shows, so that a
// huge file cannot exhaust the memory of the server. A larger file is not cut, it shows the notice with the download.
const maxTextBytes = 2 * 1024 * 1024 // 2 MiB

// thumbnailMaxHeight is the height, which the picture of an image takes at most, see [Thumbnail].
const thumbnailMaxHeight ui.Length = "10rem"

// viewerHeight fills the room below the header of the full screen preview, so that the preview does not scroll beside
// the viewer itself.
const viewerHeight ui.Length = "calc(100dvh - 9rem)"

// File is a file, which a preview shows.
type File struct {
	// ID identifies the file within the window, e.g. the id of a drive file. The preview keeps under it whether it is
	// open and what it loaded, thus the same file shown twice in a window needs two ids. Required.
	ID string
	// Name is the file name, which the preview shows and the download takes. Required.
	Name string
	// MimeType classifies the content, e.g. "image/png". Optional: without it, the extension of the name decides.
	MimeType string
	// Open reads the content, for the preview and the download. If the reader is also an [io.Seeker], the link of the
	// window supports range requests, so that a video can be wound. Required.
	Open func() (io.ReadCloser, error)
	// URI is the address of the content, which an image, a video or a PDF loads instead of a link of the window to
	// Open, e.g. an endpoint of your own. It must deliver the content isolated, see
	// [go.wdy.de/nago/presentation/core/http.IsolateContent]. Optional.
	URI core.URI
}

// Kind classifies the file, see [KindOf].
func (f File) Kind() Kind {
	return KindOf(f.Name, f.MimeType)
}

// mediaType returns the media type of the file, or the one of the extension of its name, or a generic one.
func (f File) mediaType() string {
	if f.MimeType != "" {
		return f.MimeType
	}

	if t := mime.TypeByExtension(filepath.Ext(f.Name)); t != "" {
		return t
	}

	return "application/octet-stream"
}

// Thumbnail shows an image as a small picture and any other file as a chip with its name. A click on it opens the
// full screen preview, see [Overlay].
func Thumbnail(wnd core.Window, f File) core.View {
	presented := core.StateOf[bool](wnd, stateID(f.ID, "open"))
	open := func() {
		presented.Set(true)
	}

	label := strOpenX.Get(wnd, i18n.String("name", f.Name))
	openerID := stateID(f.ID, "opener")

	var thumb core.View
	if uri := contentURI(wnd, f); f.Kind() == KindImage && uri != "" {
		thumb = ui.VStack(
			ui.Image().
				URI(uri).
				ObjectFit(ui.FitContain).
				AccessibilityLabel(f.Name).
				Frame(ui.Frame{MaxWidth: ui.Full, MaxHeight: thumbnailMaxHeight}),
		).
			Action(open).
			ID(openerID).
			Border(ui.Border{}.Radius(ui.L8)).
			AccessibilityLabel(label)
	} else {
		thumb = ui.HStack(
			ui.ImageIcon(iconOf(f.Kind())).Frame(ui.Frame{}.Size(ui.L16, ui.L16)),
			ui.Text(f.Name).Font(ui.Small),
		).
			Action(open).
			ID(openerID).
			Gap(ui.L4).
			Alignment(ui.Center).
			Border(ui.Border{}.Radius(ui.L8).Width(ui.L1).Color(ui.M5)).
			Padding(ui.Padding{}.Horizontal(ui.L8).Vertical(ui.L4)).
			AccessibilityLabel(label)
	}

	return ui.VStack(
		thumb,
		overlay(wnd, presented, f, openerID),
	).Alignment(ui.Leading)
}

// iconOf returns the icon of a chip.
func iconOf(kind Kind) core.SVG {
	switch kind {
	case KindImage:
		return icons.FileImage
	case KindMarkdown, KindText, KindPDF:
		return icons.FileLines
	default:
		return icons.File
	}
}

// Overlay renders a full screen preview of the file while presented is true: an image, a video or a PDF in its
// viewer, markdown as rich text, any other UTF-8 text in a read-only code editor and everything else as a notice
// with a prominent download. So does an image or a video, which the browser cannot load. Its header shows the name, a
// download and a close button, which gets the focus, so that a screen reader announces the preview. The preview is a
// [ui.Modal], thus it lies above everything, which is already open, Escape closes only the preview, and beside a
// [ui.Dock] it takes the remaining room.
func Overlay(wnd core.Window, presented *core.State[bool], f File) core.View {
	return overlay(wnd, presented, f, "")
}

// overlay implements [Overlay]. When the preview closes, the focus returns to the element with the id opener, if
// not empty.
func overlay(wnd core.Window, presented *core.State[bool], f File, opener string) core.View {
	if !presented.Get() {
		return nil
	}

	closeFn := func() {
		presented.Set(false)
	}

	// The close button gets the focus, so that a screen reader announces the preview. The request is posted, thus it
	// follows the rendering of the preview, which the frontend shows first.
	closeID := stateID(f.ID, "close")
	core.OnAppear(wnd, stateID(f.ID, "focus"), func(context.Context) {
		wnd.Post(func() { wnd.RequestFocus(closeID) })
	})
	if opener != "" {
		core.OnDisappear(wnd, stateID(f.ID, "refocus"), func(context.Context) {
			wnd.Post(func() { wnd.RequestFocus(opener) })
		})
	}

	header := ui.HStack(
		// a long name gives way, so that the buttons stay visible in a narrow window or beside a dock
		ui.Text(f.Name).
			Font(ui.TitleMedium).
			WhiteSpace(ui.WhiteSpaceNoWrap).
			Ellipsis(true).
			AccessibilityLabel(f.Name),
		ui.Spacer(),
		ui.TertiaryButton(func() {
			Download(wnd, f)
		}).PreIcon(icons.Download).Title(strDownload.Get(wnd)).Frame(ui.Frame{}.PreventShrink()),
		ui.TertiaryButton(closeFn).
			PreIcon(icons.Close).
			AccessibilityLabel(strClose.Get(wnd)).
			ID(closeID).
			Frame(ui.Frame{}.PreventShrink()),
	).
		Alignment(ui.Center).
		Gap(ui.L8).
		FullWidth().
		Padding(ui.Padding{}.All(ui.L16))

	// without a frame, the modal gives the content its own size
	content := ui.VStack(
		header,
		ui.HLine(),
		ui.ScrollView(
			ui.VStack(previewContent(wnd, f)).Alignment(ui.Center).FullWidth().Padding(ui.Padding{}.All(ui.L16)),
		).Frame(ui.Frame{Height: "calc(100dvh - 5rem)"}.FullWidth()),
	).
		BackgroundColor(ui.M1)

	return ui.Modal(content).OnDismissRequest(closeFn)
}

// previewContent builds the actual preview of the file, or the notice without preview.
func previewContent(wnd core.Window, f File) core.View {
	// the browser reports, that it cannot show an image or a video; the next time the preview opens, it tries again
	unloadable := core.StateOf[bool](wnd, stateID(f.ID, "unloadable"))
	if unloadable.Get() {
		return noPreview(wnd, f)
	}

	onLoadError := func() {
		unloadable.Set(true)
	}

	switch f.Kind() {
	case KindImage:
		if uri := contentURI(wnd, f); uri != "" {
			return ui.Image().
				URI(uri).
				ObjectFit(ui.FitContain).
				OnLoadError(onLoadError).
				AccessibilityLabel(f.Name).
				Frame(ui.Frame{MaxWidth: ui.Full, Height: viewerHeight})
		}

	case KindVideo:
		if uri := contentURI(wnd, f); uri != "" {
			return video.Video(uri).
				Controls(true).
				PlaysInline(true).
				OnLoadError(onLoadError).
				Frame(ui.Frame{MaxWidth: ui.Full, Height: viewerHeight})
		}

	case KindPDF:
		if uri := contentURI(wnd, f); uri != "" {
			return ui.PDF(uri).Frame(ui.Frame{Height: viewerHeight}.FullWidth())
		}

	case KindMarkdown:
		if text, ok := readText(wnd, f); ok {
			// a file may come from someone else, thus an external link opens only after the user saw its address
			return ui.VStack(markdown.RichText(text).ConfirmExternalLinks(true)).
				Alignment(ui.Leading).
				Frame(ui.Frame{MaxWidth: ui.L880}.FullWidth())
		}

	case KindText:
		if text, ok := readText(wnd, f); ok {
			return ui.CodeEditor(text).
				Language(languageForFilename(f.Name)).
				Disabled(true).
				Frame(ui.Frame{Height: viewerHeight}.FullWidth())
		}
	}

	return noPreview(wnd, f)
}

// noPreview renders the notice shown when a file cannot be previewed, with a prominent download button.
func noPreview(wnd core.Window, f File) core.View {
	return ui.VStack(
		ui.ImageIcon(icons.ExclamationCircle),
		ui.Text(f.Name).Font(ui.TitleMedium),
		ui.Text(strNoPreviewDesc.Get(wnd)).Color(ui.ColorText),
		ui.PrimaryButton(func() {
			Download(wnd, f)
		}).PreIcon(icons.Download).Title(strDownload.Get(wnd)),
	).
		Gap(ui.L16).
		Alignment(ui.Center).
		Frame(ui.Frame{Height: "calc(100dvh - 10rem)"}.FullWidth())
}

// Download lets the browser save the file. Call it from an action, not while rendering.
func Download(wnd core.Window, f File) {
	if f.Open == nil {
		return
	}

	rf := core.NewReaderFile(f.Open).SetName(f.Name)
	rf.SetMimeType(f.mediaType())

	wnd.ExportFiles(core.ExportFilesOptions{
		ID:    stateID(f.ID, "download"),
		Files: []core.File{rf},
	})
}

// contentURI returns the address, which an image, a video or a PDF loads: the one of the file or a link of the
// window, which is kept as long as the file is shown, so that a new rendering does not load the content again.
// It is empty, if there is no link.
func contentURI(wnd core.Window, f File) core.URI {
	if f.URI != "" {
		return f.URI
	}

	if f.Open == nil {
		return ""
	}

	sharer, ok := wnd.(uriSharer)
	if !ok {
		return ""
	}

	return core.StateOf[core.URI](wnd, stateID(f.ID, "uri")).Init(func() core.URI {
		mediaType := f.mediaType()
		uri, err := sharer.AsURI(func() (io.Reader, error) {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}

			// the media type makes the browser show an SVG, the link delivers it isolated, see IsolateContent
			typed := typedReader{ReadCloser: r, mediaType: mediaType}
			if seeker, ok := r.(io.Seeker); ok {
				return seekableTypedReader{typedReader: typed, Seeker: seeker}, nil
			}

			return typed, nil
		})
		if err != nil {
			slog.Error("file preview: cannot link the content", "file", f.Name, "err", err.Error())
			return ""
		}

		return uri
	}).Get()
}

// uriSharer is a window, which links a stream, see the AsURI of the window of a scope.
type uriSharer interface {
	AsURI(open func() (io.Reader, error)) (core.URI, error)
}

// typedReader tells the link of a window the media type of its content, see [core.ReaderWithMimeType].
type typedReader struct {
	io.ReadCloser
	mediaType string
}

func (r typedReader) MimeType() string {
	return r.mediaType
}

// seekableTypedReader keeps, that the content can be read from any position, so that the link of the window answers range
// requests, which a video needs to be wound.
type seekableTypedReader struct {
	typedReader
	io.Seeker
}

// text is a loaded text and whether it could be loaded.
type text struct {
	Text string
	OK   bool
}

// readText returns the file as a string, if it is valid UTF-8 and not larger than maxTextBytes. It is loaded once while
// the file is shown.
func readText(wnd core.Window, f File) (string, bool) {
	t := core.StateOf[text](wnd, stateID(f.ID, "text")).Init(func() text {
		if f.Open == nil {
			return text{}
		}

		reader, err := f.Open()
		if err != nil {
			slog.Error("file preview: cannot open text", "file", f.Name, "err", err.Error())
			return text{}
		}
		defer reader.Close()

		// one byte more tells a larger file from one of exactly the limit
		buf, err := io.ReadAll(io.LimitReader(reader, maxTextBytes+1))
		if err != nil {
			slog.Error("file preview: cannot read text", "file", f.Name, "err", err.Error())
			return text{}
		}

		if len(buf) > maxTextBytes || !utf8.Valid(buf) {
			return text{}
		}

		return text{Text: string(buf), OK: true}
	}).Get()

	return t.Text, t.OK
}

// stateID returns the id of a state of the preview of a file.
func stateID(id, what string) string {
	return fmt.Sprintf("nago.filepreview.%s.%s", id, what)
}
