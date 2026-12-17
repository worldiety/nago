---
title: Markdown
---

Package `presentation/ui/markdown` turns Markdown (GitHub flavored, parsed with goldmark) into views, e.g. for
texts from a CMS or answers of an AI model. `RichText` converts the Markdown to HTML and shows it in a
[Rich Text](../../basic/rich_text/). `Render` without the `RichText` option builds native views instead: headings,
paragraphs, bold, italic and inline code, links including bare addresses, nested lists with bullets, numbers or check
marks, quotes, code blocks, tables and horizontal rules. In both, each line break of the source is a line break of the
text.

Native views have limits. Headings and the texts of links are shown without inner formatting, images by their
alternative text, and struck through text keeps its tildes. The tags of raw HTML are omitted, but not the text between
them.

In a narrow space, the cells of a native table wrap their texts, and the table scrolls horizontally, if even its longest
words do not fit.

![Markdown](markdown.webp)

```go
VStack(
	markdown.RichText("Nago renders **bold** and *italic* text:\n\n- lists\n- [links](https://www.nago.dev)"),
	markdown.Render(markdown.Options{Window: wnd}, []byte("## Release notes\n\nRead the [documentation](https://www.nago.dev).")),
).Alignment(Leading).Gap(L32).Frame(Frame{Width: L480})
```

`markdown.Options` has the fields `Window` (required for links in native views), `RichText` (render as HTML
instead of native views), `TrimParagraph` (remove the enclosing paragraph of the HTML, so that a single line
needs no extra spacing), `LabelFor` (turn the plain texts of native views into labels of the component with the
given ID, e.g. of a checkbox, so that a click on the text toggles it; links stay links) and `LinkTarget` (a function
which returns the address that a link of native views opens instead of the one in the source, e.g. to resolve a
relative path against the root of the application; if it is empty, only the text is shown). `Render` calls it for all
links before it returns, so it may also be used to check the addresses of a source. The function `RichText`
sets the options `RichText` and `TrimParagraph`. Native headings use `ContentHeading`, so a `#` heading does not
rename the browser tab.

## Constructors

| Constructor | Description |
|-------------|-------------|
| `func RichText(value string) ui.TRichText` | RichText is a little helper factory to get some markdown text into a RichText. |
| `func Render(opts Options, source []byte) core.View` | Render parses the given source as a markdown dialect and interprets it as views. |

## Methods

The package has no component type of its own. `RichText` returns a `ui.TRichText`, see the methods of
[Rich Text](../../basic/rich_text/).

## Related

- [Rich Text](../../basic/rich_text/), [Rich Text Editor](../rich_text_editor/), [Text](../../basic/text/)
- Tutorials: [AI](/docs/examples/tutorial-77-ai/)
