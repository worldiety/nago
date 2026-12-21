---
title: File Preview
---

The file preview shows files: an image as a small picture and any other file as a chip with its name. A click, or
enter on the focused picture, opens a full screen preview with the name, a download and a close button. Use it
wherever a user should look at a file without leaving the page, e.g. at the attachments of a message. The
[Drive Management](/docs/systems/drive_management/) and the chat of the [AI Management](/docs/systems/ai_management/)
use it. It lives in package `presentation/ui/filepreview`.

![File Preview](file_preview.webp)

```go
func memFile(id, name, mimeType string, data []byte) filepreview.File {
	return filepreview.File{
		ID:       id,
		Name:     name,
		MimeType: mimeType,
		Open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(data)), nil
		},
	}
}

files := []filepreview.File{
	memFile("gallery-chart", "chart.png", "image/png", chartPNG()),
	memFile("gallery-logo", "logo.svg", "image/svg+xml", []byte(logoSVG)),
	memFile("gallery-report", "report.pdf", "application/pdf", reportPDF()),
	memFile("gallery-numbers", "numbers.csv", "text/csv", []byte("month;sales\nJanuary;120\n")),
}

var views []core.View
for _, f := range files {
	views = append(views, filepreview.Thumbnail(wnd, f))
}

return HStack(views...).Gap(L8).Alignment(Center)
```

The full screen preview depends on the kind of the file, see `filepreview.KindOf`:

| Kind | Shown as |
|---|---|
| `KindImage` | PNG, JPEG, GIF, WEBP, BMP and SVG as an image |
| `KindVideo` | the video player |
| `KindPDF` | the [PDF viewer](../../basic/pdf/) |
| `KindMarkdown` | rich text |
| `KindText` | any other UTF-8 text, e.g. CSV, JSON or Go, in a read-only [code editor](../code_editor/) |
| `KindNone` | a notice with a prominent download |

![Full screen preview](file_preview_open.webp)

The media type decides; without one, or with `application/octet-stream`, the extension of the name decides. Text and
markdown are read once while the preview is open; one larger than 2 MiB is not cut, but shows the notice with the
download. So does an image or a video, which the browser cannot load, e.g. a HEIC in Chrome.

The preview never embeds the content of a file into the page. An image, a video or a PDF loads it from an address:
`File.URI`, if set, otherwise a link of the window, which delivers the file only to the session and the user of the
window. Thus an SVG is shown as an isolated image and a script in it never runs. Both the links of the window and the
drive endpoint deliver a file with `X-Content-Type-Options: nosniff` and, except for a PDF,
`Content-Security-Policy: sandbox`, so that a file opened as a page of its own runs without scripts and without the
origin of the application. Use `IsolateContent` of `presentation/core/http` for an endpoint of your own, which you
pass as `File.URI`.

The preview is a [Modal](../../feedback-and-overlay/modal/): it lies above everything, which is already open, e.g. a
dialog, and Escape closes only the preview. Beside a dock, e.g. an assistant, it takes the remaining room. When it opens,
its close button gets the focus, so that a screen reader announces it. When it closes, the focus returns to the picture
or the chip.

## Constructors

| Constructor | Description |
|---|---|
| `func Thumbnail(wnd core.Window, f File) core.View` | Thumbnail shows an image as a small picture and any other file as a chip with its name. A click on it opens the full screen preview. |
| `func Overlay(wnd core.Window, presented *core.State[bool], f File) core.View` | Overlay renders a full screen preview of the file while presented is true. Use it, if your own view opens the preview, e.g. a row of a table. |

## Functions

| Function | Description |
|---|---|
| `func Download(wnd core.Window, f File)` | Download lets the browser save the file. Call it from an action, not while rendering. |
| `func KindOf(name, mimeType string) Kind` | KindOf classifies a file by its media type and the extension of its name. |

## File

| Field | Description |
|---|---|
| `ID string` | identifies the file within the window; the preview keeps under it whether it is open and what it loaded. Required. |
| `Name string` | the file name, which the preview shows and the download takes. Required. |
| `MimeType string` | classifies the content, e.g. `image/png`. Optional. |
| `Open func() (io.ReadCloser, error)` | reads the content, for the preview and the download. If the reader is also an `io.Seeker`, the link of the window supports range requests, so that a video can be wound. Required. |
| `URI core.URI` | the address of the content, which an image, a video or a PDF loads instead of a link of the window. Optional. |

`File.Kind()` returns `KindOf(f.Name, f.MimeType)`.

## Related

- [Image](../../basic/image/), [PDF](../../basic/pdf/), [Code Editor](../code_editor/)
- [Drive Management](/docs/systems/drive_management/), [AI Management](/docs/systems/ai_management/#attachments)
