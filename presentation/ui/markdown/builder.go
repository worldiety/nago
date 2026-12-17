// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package markdown

import (
	"bufio"
	"bytes"
	stdhtml "html"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer/html"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// builder turns the nodes of a parsed document into views.
type builder struct {
	opts   Options
	source []byte
}

// blocks returns the views of the block nodes below parent.
func (b builder) blocks(parent ast.Node) []core.View {
	var res []core.View
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		if view := b.block(n); view != nil {
			res = append(res, view)
		}
	}

	return res
}

func (b builder) block(n ast.Node) core.View {
	switch n := n.(type) {
	case *ast.Heading:
		// this is a limitation of nago: the heading type just accepts plain text.
		// Besides, a heading of a document must not rename the browser tab.
		return ui.ContentHeading(n.Level, plainText(b.runs(n, run{})))
	case *ast.Paragraph, *ast.TextBlock:
		return b.textLayout(b.runs(n, run{}))
	case *ast.List:
		return b.list(n)
	case *ast.Blockquote:
		return ui.VStack(b.blocks(n)...).
			HtmlTag("blockquote").
			Alignment(ui.Leading).
			Gap(ui.L16).
			FullWidth().
			WithPadding(ui.Padding{Left: ui.L16}).
			Border(ui.Border{LeftWidth: ui.L4, LeftColor: ui.M5})
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		return b.code(b.lines(n))
	case *ast.ThematicBreak:
		return ui.HLine()
	case *extast.Table:
		return b.table(n)
	case *ast.HTMLBlock:
		source := b.lines(n)
		if n.HasClosure() {
			source += string(n.ClosureLine.Value(b.source))
		}

		if txt := htmlText(source); txt != "" {
			return b.textLayout([]run{{text: txt}})
		}

		return nil
	case *ast.LinkReferenceDefinition:
		return nil // only the target of links elsewhere
	default:
		// a block, which is not known here, shows at least its content
		if n.HasChildren() && n.FirstChild().Type() == ast.TypeInline {
			return b.textLayout(b.runs(n, run{}))
		}

		if n.HasChildren() {
			return ui.VStack(b.blocks(n)...).Alignment(ui.Leading).Gap(ui.L16).FullWidth()
		}

		return b.code(b.lines(n))
	}
}

// lines returns the source of a block without inline nodes.
func (b builder) lines(n ast.Node) string {
	return string(n.Lines().Value(b.source))
}

func (b builder) code(code string) core.View {
	txt := b.label(ui.Text(strings.TrimSuffix(code, "\n")).
		Font(ui.MonoMedium).
		WhiteSpace(ui.WhiteSpacePreWrap).
		WordBreak(ui.WordBreakBreakWord))

	return ui.VStack(txt).
		Alignment(ui.Leading).
		BackgroundColor(ui.M3).
		FullWidth().
		WithPadding(ui.Padding{}.All(ui.L16)).
		Border(ui.Border{}.Radius(ui.L8))
}

// list returns a row for each item, with its marker beside its content, so that wrapped lines and nested blocks are
// indented.
func (b builder) list(list *ast.List) core.View {
	gap := ui.L16
	if list.IsTight {
		gap = ui.L4
	}

	tag := "ul"
	width := 1
	if list.IsOrdered() {
		tag = "ol"
		width = len(strconv.Itoa(list.Start+list.ChildCount()-1)) + 1
	}

	var items []core.View
	number := list.Start
	for n := list.FirstChild(); n != nil; n = n.NextSibling() {
		marker := "•"
		if list.IsOrdered() {
			marker = strconv.Itoa(number) + string(list.Marker)
			number++
		} else if box := taskOf(n); box != nil {
			marker = "☐"
			if box.IsChecked {
				marker = "☑"
			}
		}

		items = append(items, ui.HStack(
			// as wide as the widest marker of the list, so that the contents of the items are aligned
			ui.VStack(b.label(ui.Text(marker))).
				Alignment(ui.Trailing).
				Frame(ui.Frame{MinWidth: ui.Length(strconv.FormatFloat(0.5+0.6*float64(width), 'f', 1, 64) + "rem"), FlexPreventShrink: true}),
			ui.VStack(b.blocks(n)...).
				Alignment(ui.Leading).
				Gap(gap).
				Frame(ui.Frame{MinWidth: "0"}.Grow()),
		).
			HtmlTag("li").
			Alignment(ui.TopLeading).
			Gap(ui.L8).
			FullWidth())
	}

	return ui.VStack(items...).HtmlTag(tag).Alignment(ui.Leading).Gap(gap).FullWidth()
}

// taskOf returns the check box of a list item like "- [x] done", which is the first inline node of the item.
func taskOf(item ast.Node) *extast.TaskCheckBox {
	if item.FirstChild() == nil {
		return nil
	}

	box, _ := item.FirstChild().FirstChild().(*extast.TaskCheckBox)
	return box
}

func (b builder) table(table *extast.Table) core.View {
	alignment := func(cell ast.Node) ui.Alignment {
		if c, ok := cell.(*extast.TableCell); ok {
			switch c.Alignment {
			case extast.AlignRight:
				return ui.Trailing
			case extast.AlignCenter:
				return ui.Center
			}
		}

		return ui.Leading
	}

	var columns []ui.TTableColumn
	var rows []ui.TTableRow
	for n := table.FirstChild(); n != nil; n = n.NextSibling() {
		if _, ok := n.(*extast.TableHeader); ok {
			for cell := n.FirstChild(); cell != nil; cell = cell.NextSibling() {
				columns = append(columns, ui.TableColumn(b.cell(b.runs(cell, run{bold: true}))).Alignment(alignment(cell)))
			}

			continue
		}

		var cells []ui.TTableCell
		for cell := n.FirstChild(); cell != nil; cell = cell.NextSibling() {
			cells = append(cells, ui.TableCell(b.cell(b.runs(cell, run{}))).Alignment(alignment(cell)))
		}

		rows = append(rows, ui.TableRow(cells...))
	}

	view := ui.Table(columns...).
		Rows(rows...).
		CellPadding(ui.Padding{}.Horizontal(ui.L16).Vertical(ui.L8)).
		Frame(ui.Frame{}.FullWidth())

	// The cells wrap their texts first, and the table scrolls, if even the longest words do not fit. The horizontal axis
	// alone would never wrap. The column of the grid is never wider than the available space, otherwise the table would
	// widen everything around it.
	return ui.Grid(
		ui.GridCell(ui.ScrollView(view).Axis(ui.ScrollViewAxisBoth).FullWidth()),
	).Columns(1).FullWidth()
}

// run is a piece of text with the same formatting.
type run struct {
	text               string
	bold, italic, code bool
	link               bool
	href               string // the address of a link as in the source, see [Options.LinkTarget]
	lineBreak          bool   // the line ends after the text
}

// runs returns the text of the inline nodes below parent. The style is the formatting of the parent.
func (b builder) runs(parent ast.Node, style run) []run {
	var res []run
	add := func(runs ...run) {
		for _, r := range runs {
			// the parser splits a text at each special character, even if it has no effect
			if last := len(res) - 1; last >= 0 && !r.link && res[last].sameStyle(r) && !res[last].lineBreak {
				res[last].text += r.text
				res[last].lineBreak = r.lineBreak
				continue
			}

			if r.text != "" || r.lineBreak {
				res = append(res, r)
			}
		}
	}

	with := func(text string) run {
		r := style
		r.text = text
		return r
	}

	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.Text:
			r := with(string(n.Value(b.source)))
			if !n.IsRaw() {
				r.text = unescape(n.Value(b.source))
			}

			r.lineBreak = n.SoftLineBreak() || n.HardLineBreak()
			add(r)
		case *ast.String:
			add(with(string(n.Value)))
		case *ast.CodeSpan:
			var buf strings.Builder
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					buf.Write(t.Value(b.source))
				}
			}

			r := with(strings.ReplaceAll(buf.String(), "\n", " "))
			r.code = true
			add(r)
		case *ast.Emphasis:
			inner := style
			if n.Level == 1 {
				inner.italic = true
			} else {
				inner.bold = true
			}

			add(b.runs(n, inner)...)
		case *extast.Strikethrough:
			// this is a limitation of nago: a text cannot be struck through
			add(with("~~"))
			add(b.runs(n, style)...)
			add(with("~~"))
		case *ast.Link:
			add(linkRun(b.runs(n, style), style, unescape(n.Destination)))
		case *ast.AutoLink:
			href := string(n.URL(b.source))
			if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(href), "mailto:") {
				href = "mailto:" + href
			}

			add(linkRun([]run{with(string(n.Label(b.source)))}, style, href))
		case *ast.Image:
			alt := b.runs(n, style)
			if len(alt) == 0 {
				alt = []run{with(unescape(n.Destination))}
			}

			add(alt...)
		case *ast.RawHTML:
			if isLineBreak(string(n.Segments.Value(b.source))) {
				r := with("")
				r.lineBreak = true
				add(r)
			}
		case *extast.TaskCheckBox:
			// the marker of the list item, see taskOf
		default:
			add(b.runs(n, style)...)
		}
	}

	return res
}

func (r run) sameStyle(other run) bool {
	return r.bold == other.bold && r.italic == other.italic && r.code == other.code && r.link == other.link
}

// linkRun joins the runs of the label of a link, because the link type of nago just accepts plain text. The formatting
// is kept, if it is the same for the entire label.
func linkRun(label []run, style run, href string) run {
	if len(label) == 1 {
		style = label[0]
	}

	style.text = plainText(label)
	if style.text == "" {
		style.text = href
	}

	style.link = true
	style.href = href
	style.lineBreak = false
	return style
}

func plainText(runs []run) string {
	var buf strings.Builder
	for i, r := range runs {
		buf.WriteString(r.text)
		if r.lineBreak && i < len(runs)-1 {
			buf.WriteString(" ")
		}
	}

	return buf.String()
}

// textLayout returns the runs as a paragraph. A word, which is longer than a line, e.g. an address, is broken instead of
// being cut off.
func (b builder) textLayout(runs []run) core.View {
	return b.inline(runs, ui.WordBreakBreakWord)
}

// cell returns the runs as the content of a cell. Its words stay whole, because the table scrolls instead.
func (b builder) cell(runs []run) core.View {
	return b.inline(runs, ui.WordBreakNormal)
}

func (b builder) inline(runs []run, wordBreak ui.WordBreak) core.View {
	var res []core.View
	for _, r := range runs {
		res = append(res, b.text(r, wordBreak))
	}

	return ui.TextLayout(res...)
}

func (b builder) text(r run, wordBreak ui.WordBreak) core.View {
	txt := ui.Text(r.text)
	if r.link {
		href := r.href
		if b.opts.LinkTarget != nil {
			href = b.opts.LinkTarget(href)
		}

		target := "_blank"
		if strings.HasPrefix(href, "mailto:") || strings.HasPrefix(href, "tel:") {
			target = "_parent" // another application opens it, thus a new tab would stay empty
		}

		txt = ui.Link(b.opts.Window, r.text, href, target)
	}

	var font ui.Font
	if r.bold {
		font.Weight = ui.HeadlineAndTitleFontWeight
	}

	if r.italic {
		font.Style = ui.ItalicFontStyle
	}

	if r.code {
		font.Name = ui.MonoFontName
	}

	txt = txt.Font(font).LineBreak(r.lineBreak).WordBreak(wordBreak)
	if r.link {
		return txt
	}

	return b.label(txt)
}

func (b builder) label(txt ui.TText) core.View {
	if b.opts.LabelFor == "" {
		return txt
	}

	return txt.LabelFor(b.opts.LabelFor)
}

// unescape resolves the escaped characters and the entities of a source text, e.g. \* and &amp;.
func unescape(source []byte) string {
	if !bytes.ContainsAny(source, `\&`) {
		return string(source)
	}

	// the writer of the HTML resolves them, so both renderings show the same text
	var buf bytes.Buffer
	w := bufio.NewWriter(&buf)
	html.DefaultWriter.Write(w, source)
	_ = w.Flush() // a buffer does not fail

	return stdhtml.UnescapeString(buf.String())
}

// isLineBreak tells if the tag is a <br>, e.g. within the cell of a table, which has no other way to break a line.
func isLineBreak(tag string) bool {
	return strings.TrimRight(strings.ToLower(tag), " />") == "<br"
}

// htmlText returns the text between the tags of the given HTML, but neither scripts, styles nor comments.
func htmlText(source string) string {
	var buf strings.Builder
	hidden := false
	for z := xhtml.NewTokenizer(strings.NewReader(source)); ; {
		switch z.Next() {
		case xhtml.ErrorToken:
			return strings.Join(strings.Fields(buf.String()), " ")
		case xhtml.StartTagToken, xhtml.EndTagToken, xhtml.SelfClosingTagToken:
			token := z.Token()
			hidden = token.Type == xhtml.StartTagToken && (token.DataAtom == atom.Script || token.DataAtom == atom.Style)
			switch token.DataAtom {
			case atom.A, atom.B, atom.Code, atom.Em, atom.I, atom.Small, atom.Span, atom.Strong, atom.Sub, atom.Sup, atom.U:
			default:
				buf.WriteString(" ") // e.g. between two paragraphs or list items
			}
		case xhtml.TextToken:
			if !hidden {
				buf.Write(z.Text())
			}
		}
	}
}
