// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package markdown

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

type Options struct {
	Window        core.Window // the Window is required for links to work properly
	RichText      bool
	TrimParagraph bool
	// LabelFor turns the plain texts into labels of the component with the given ID, e.g. of a checkbox, so that a
	// click on the text toggles it. Links stay links. It is ignored for RichText.
	LabelFor string
	// LinkTarget returns the address, which a link opens instead of the given one from the source, e.g. to resolve a
	// relative path against the root of the application. It is called for each link including bare addresses, before
	// [Render] returns, so that it may also be used to check the addresses of a source. Escaped characters and entities
	// of the address are already resolved. If the result is empty, only the text of the link is shown. It is not called
	// for links in headings, which show only their text anyway, and ignored for RichText.
	LinkTarget func(href string) string
}

// RichText is a little helper factory to get some markdown text into a RichText.
func RichText(value string) ui.TRichText {
	return markdown(Options{RichText: true, TrimParagraph: true}, []byte(value))
}

func markdown(opts Options, source []byte) ui.TRichText {
	md := newMd()
	var buf bytes.Buffer
	if err := md.Convert(source, &buf); err != nil {
		return ui.RichText(err.Error())
	}

	b := buf.Bytes()
	if opts.TrimParagraph {
		b = bytes.TrimSpace(b)
		if bytes.HasPrefix(b, []byte("<p>")) {
			b = b[3:]
		}

		if bytes.HasSuffix(b, []byte("</p>")) {
			b = b[:len(b)-4]
		}
	}

	return ui.RichText(string(b)).FullWidth()
}

func newMd() goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			html.WithHardWraps(),
			html.WithXHTML(),
		),
	)
}

// Render parses the given source as a markdown dialect and interprets it as views.
//
// It supports headings, paragraphs, bold, italic and inline code, links including bare addresses, nested lists with
// bullets, numbers or check marks, quotes, code blocks, tables and horizontal rules. As for [RichText], each line break
// of the source is a line break of the text. Headings and the texts of links are shown without inner formatting, images
// by their alternative text, and struck through text keeps its tildes. The tags of raw HTML are omitted, but not the
// text between them.
func Render(opts Options, source []byte) core.View {
	if opts.RichText {
		return markdown(opts, source)
	}

	b := builder{opts: opts, source: source}
	doc := newMd().Parser().Parse(text.NewReader(source))

	return ui.VStack(b.blocks(doc)...).Alignment(ui.Leading).Gap(ui.L16).FullWidth()
}
