// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package markdown_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/markdown"
)

// The heading of a rendered document, e.g. of a file preview, must not rename the browser tab, unlike the heading
// of the page itself.
func TestHeadingDoesNotSetTheWindowTitle(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.markdowntest")
		cfg.RootView(".", func(wnd core.Window) core.View {
			return ui.VStack(
				ui.H1("Page"),
				markdown.Render(markdown.Options{Window: wnd}, []byte("# Document\n\ntext")),
			)
		})
	})

	w := app.Open(t, nil, ".")
	w.Find(nagotest.Text("Document")).Exactly(1)
	titles := w.FindAll(nagotest.Type[*proto.WindowTitle]())
	titles.Exactly(1)
	if got := string(titles.Node().Component.(*proto.WindowTitle).Value); got != "Page" {
		t.Fatalf("expected the title of the page, got %q", got)
	}
}

// The plain texts become labels of the given component, e.g. of a checkbox, but links stay links.
func TestLabelFor(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.markdowntest")
		cfg.RootView(".", func(wnd core.Window) core.View {
			return markdown.Render(markdown.Options{Window: wnd, LabelFor: "box"}, []byte("I accept the [terms](/terms) now."))
		})
	})

	w := app.Open(t, nil, ".")
	for _, text := range []string{"I accept the ", " now."} {
		n := w.Find(nagotest.Text(text)).Node().Component.(*proto.TextView)
		if n.LabelFor != "box" {
			t.Fatalf("%q: expected a label of the box, got %q", text, n.LabelFor)
		}
	}

	if n := w.Find(nagotest.Text("terms")).Node().Component.(*proto.TextView); n.LabelFor != "" {
		t.Fatalf("a link must not be a label, got %q", n.LabelFor)
	}
}

// outline renders the markdown natively and returns the views as text: a line for each block, whose texts are
// formatted like the markdown again and whose line breaks are shown as a slash. The content of a list item, of a quote
// and of a table is indented below it.
func outline(t *testing.T, source string) string {
	t.Helper()

	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.markdowntest")
		cfg.RootView(".", func(wnd core.Window) core.View {
			return markdown.Render(markdown.Options{Window: wnd}, []byte(source))
		})
	})

	var lines []string
	inText := false // the current line consists of inline texts
	w := app.Open(t, nil, ".")
	w.FindAll(nagotest.Where("any", func(n nagotest.Node) bool {
		indent := ""
		inline := false
		for _, p := range n.Parents {
			switch p := p.(type) {
			case *proto.Stack:
				if p.HtmlTag == "li" || p.HtmlTag == "blockquote" {
					indent += "  "
				}
			case *proto.Table:
				indent += "  "
			case *proto.TextLayout:
				inline = true
			}
		}

		switch c := n.Component.(type) {
		case *proto.TextLayout:
			lines = append(lines, indent)
			inText = true
		case *proto.Stack:
			if c.HtmlTag != "" && c.HtmlTag != "li" {
				lines = append(lines, indent+string(c.HtmlTag))
			}
		case *proto.Table:
			lines = append(lines, indent+"table")
		case *proto.Divider:
			lines = append(lines, indent+"divider")
		case *proto.TextView:
			text := string(c.Value)
			if c.Font.Weight >= 700 {
				text = "**" + text + "**"
			}
			if ui.FontStyle(c.Font.Style) == ui.ItalicFontStyle {
				text = "*" + text + "*"
			}
			if strings.Contains(string(c.Font.Name), "Mono") {
				text = "`" + text + "`"
			}
			if c.Link.Url != "" {
				text = fmt.Sprintf("[%s](%s)", text, c.Link.Url)
			}
			if c.LineBreak {
				text += "/"
			}

			if inline && inText {
				lines[len(lines)-1] += text
			} else {
				lines = append(lines, indent+text)
			}
		}

		return false
	}))

	return strings.Join(lines, "\n")
}

// Nothing of a document gets lost: each kind of block and of inline formatting is shown, and what nago cannot format
// is at least shown as text.
func TestRender(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"bold and italic", "Ein **fettes**, *kursives* und ***beides***.", "Ein **fettes**, *kursives* und ***beides***."},
		{"code", "Das `a \\* b` hier.", "Das `a \\* b` hier."},
		{"strikethrough keeps its tildes", "Nur ~~20~~ 15.", "Nur ~~20~~ 15."},
		{"line breaks", "eins\nzwei  \ndrei\\\nvier<br>fünf", "eins/zwei/drei/vier/fünf"},
		{"line break after a link", "[a](/a)\nb", "[a](/a)/b"},
		{"escapes and entities", `1 \* 2 &amp; 3 \&amp; f_o_o`, "1 * 2 & 3 &amp; f_o_o"},

		{"bare addresses", "Siehe https://example.org hier, www.example.org und a@example.org.",
			"Siehe [https://example.org](https://example.org) hier, [www.example.org](http://www.example.org) und [a@example.org](mailto:a@example.org)."},
		{"links", "[**a**](/a) [**b** c](/b?x=1&amp;y=2) [](/d) [r]\n\n[r]: /ref", "[**a**](/a) [b c](/b?x=1&y=2) [/d](/d) [r](/ref)"},
		{"images", "![alt](/i.png) ![](/i.png) [![logo](/i.png)](/a)", "alt /i.png [logo](/a)"},
		{"a script is no link", "[x](javascript:alert)", "x"},

		{"tight list", "- eins mit **fett** darin\n- zwei", "ul\n  •\n  eins mit **fett** darin\n  •\n  zwei"},
		{"numbers and nested list", "3. drei\n4. vier\n   - innen\n\n     Absatz", "ol\n  3.\n  drei\n  4.\n  vier\n  ul\n    •\n    innen\n    Absatz"},
		{"parentheses", "1) a", "ol\n  1)\n  a"},
		{"tasks", "- [x] fertig\n- [ ] offen", "ul\n  ☑\n  fertig\n  ☐\n  offen"},
		{"empty item", "-\n- x", "ul\n  •\n  •\n  x"},

		{"heading", "### Ein **fetter** `Code` [Link](/a)", "**Ein fetter Code Link**"},
		{"heading of two lines", "eins\nzwei\n---", "h2\n**eins zwei**\ndivider"},
		{"code block", "```go\nfunc f() {\n\tx := \"*a*\"\n}\n```", "`func f() {\n\tx := \"*a*\"\n}`"},
		{"indented code block", "    a\n      b", "`a\n  b`"},
		{"quote", "> eins\n> - zwei", "blockquote\n  eins\n  ul\n    •\n    zwei"},
		{"table", "| a | b |\n|---|---|\n| 1 | *2*<br>3 |\n| nur |", "table\n  **a**\n  **b**\n  1\n  *2*/3\n  nur\n  "},
		{"divider", "a\n\n---", "a\ndivider"},

		{"tags are omitted but not their text", "a <b>b</b>\n\n<p>c <i>d</i>.</p><p>e</p>\n\n<!-- f -->\n\n<script>\ng\n</script> h", "a b\nc d. e\nh"},
		{"empty", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := outline(t, tt.source); got != tt.want {
				t.Fatalf("got:\n%s\n\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// A click on any text of the label toggles the checkbox, also on a formatted one and on the marker of a list.
func TestLabelForOfFormattedTexts(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.markdowntest")
		cfg.RootView(".", func(wnd core.Window) core.View {
			return markdown.Render(markdown.Options{Window: wnd, LabelFor: "box"}, []byte("- I **accept** `all` https://example.org\n\n```\ncode\n```"))
		})
	})

	for _, n := range app.Open(t, nil, ".").FindAll(nagotest.Type[*proto.TextView]()).Nodes() {
		text := n.Component.(*proto.TextView)
		if isLink := text.Link.Url != ""; isLink == (text.LabelFor == "box") {
			t.Errorf("%q: link %v, label for %q", text.Value, isLink, text.LabelFor)
		}
	}
}

// The application decides which address a link opens. It gets the address of the source, also of a bare one, and the
// shown text stays as it is.
func TestLinkTarget(t *testing.T) {
	const source = "[a](v/a?x=1&amp;y=2) [c](<tel:+49 441>) https://example.org d@example.org [](v/e) [f](gone)"

	var got []string
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.markdowntest")
		cfg.RootView(".", func(wnd core.Window) core.View {
			got = nil
			return markdown.Render(markdown.Options{Window: wnd, LinkTarget: func(href string) string {
				got = append(got, href)
				switch {
				case strings.HasPrefix(href, "v/"):
					return "/" + href
				case strings.HasPrefix(href, "tel:"):
					return strings.ReplaceAll(href, " ", "")
				case href == "gone":
					return ""
				default:
					return href
				}
			}}, []byte(source))
		})
	})

	w := app.Open(t, nil, ".")
	wantCalls := []string{"v/a?x=1&y=2", "tel:+49 441", "https://example.org", "mailto:d@example.org", "v/e", "gone"}
	if !slices.Equal(got, wantCalls) {
		t.Fatalf("got %q, want %q", got, wantCalls)
	}

	for _, want := range []struct{ text, url, target string }{
		{"a", "/v/a?x=1&y=2", "_blank"},
		{"c", "tel:+49441", "_parent"},
		{"https://example.org", "https://example.org", "_blank"},
		{"d@example.org", "mailto:d@example.org", "_parent"},
		{"v/e", "/v/e", "_blank"},
		{"f", "", "_blank"},
	} {
		link := w.Find(nagotest.Text(want.text)).Node().Component.(*proto.TextView).Link
		if string(link.Url) != want.url || string(link.Target) != want.target {
			t.Errorf("%s: got %q in %q, want %q in %q", want.text, link.Url, link.Target, want.url, want.target)
		}
	}
}

// A table, which is wider than the available space, scrolls on its own instead of being cut off, and the words of its
// cells stay whole. A long word elsewhere, e.g. an address, is broken.
func TestNarrowSpace(t *testing.T) {
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.markdowntest")
		cfg.RootView(".", func(wnd core.Window) core.View {
			return markdown.Render(markdown.Options{Window: wnd}, []byte("https://example.org/a **b**\n\n- c\n\n| head |\n|---|\n| [cell](/a) *cell* |"))
		})
	})

	w := app.Open(t, nil, ".")
	scroll := w.Find(nagotest.And(nagotest.Type[*proto.ScrollView](), nagotest.Containing(nagotest.Type[*proto.Table]())))
	if axis := scroll.Node().Component.(*proto.ScrollView).Axis; axis != proto.ScrollViewAxisBoth {
		t.Errorf("the texts of the cells do not wrap with the axis %v", axis)
	}

	grid := w.Find(nagotest.And(nagotest.Type[*proto.Grid](), nagotest.Containing(nagotest.Type[*proto.ScrollView]())))
	if columns := grid.Node().Component.(*proto.Grid).Columns; columns != 1 {
		t.Errorf("the table widens everything around it without the single column, got %d", columns)
	}

	for text, want := range map[string]proto.Str{
		"https://example.org/a": "break-word", "b": "break-word", "c": "break-word",
		"head": "normal", "cell": "normal",
	} {
		for _, n := range w.FindAll(nagotest.Text(text)).Nodes() {
			if got := n.Component.(*proto.TextView).WordBreak; got != want {
				t.Errorf("%s: word break %q, want %q", text, got, want)
			}
		}
	}
}

// Render has called LinkTarget for all links, when it returns, so an application can check them without showing anything.
func TestLinkTargetBeforeRendering(t *testing.T) {
	var got []string
	markdown.Render(markdown.Options{LinkTarget: func(href string) string {
		got = append(got, href)
		return href
	}}, []byte("- [a](/a\\_b?x=1&amp;y=2)\n\n> **[b](/b)**\n\n| [c](/c) |\n|---|\n| https://example.org |"))

	if want := []string{"/a_b?x=1&y=2", "/b", "/c", "https://example.org"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
