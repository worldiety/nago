---
title: File Drop Area
linkTitle: File Drop Area
---

A file drop area receives files and folders, which the user drags from the desktop onto its content. It takes the same
`core.ImportFilesOptions` as `wnd.ImportFiles`, which opens the file dialog of the browser. Always offer such a button as
well, because nobody can drop a file with a keyboard, a screen reader or on a phone. To let the user drag views
within the window, use a [Drag and Drop Area](../dnd/) or a [Drag List](../drag_list/) instead.

![File Drop Area](file-drop-area.webp)

```go
options := core.ImportFilesOptions{
	ID:       "invoices",
	Multiple: true,
	OnSelect: core.ReceiveStreams(func(ctx context.Context, file core.SelectedFile, r io.Reader) error {
		return storeInvoice(ctx, wnd.Subject(), file.Name, r)
	}),
}

return FileDropArea(
	VStack(
		Text("Drop your invoices here or use the button."),
		SecondaryButton(func() { wnd.ImportFiles(options) }).Title("Select files"),
	).Gap(L16),
	options,
).Label("Drop to upload the invoices")
```

## Receiving files

Set exactly one of these callbacks:

| Callback | Use it for |
|----------|------------|
| `OnCompletion` | Files which are small enough to be stored temporarily by the server. It is called with each file, after it has been transferred completely. `MaxBytes` defaults to 512 MiB. |
| `OnSelect` | Everything else. It is called before anything is transferred and decides about each file. There is no limit by default, and nothing is stored in between. |

`core.ReceiveStreams` is the simplest `OnSelect`: your function reads each file directly from the connection, for example
to forward it to an object storage. The browser does not send faster than your function reads. If you do not want each
file, look at the `core.SelectedFile` yourself:

```go
OnSelect: func(files []core.SelectedFile) {
	for _, file := range files {
		switch {
		case file.Dir:
			// an empty folder has no content
		case exists(file.Path, file.Size, file.Modified):
			file.Reject(nil) // the user sees it as unchanged
		case !strings.HasSuffix(file.Name, ".pdf"):
			file.Reject(std.NewLocalizedError("Not possible", "Only PDF files are possible here."))
		default:
			file.Receive(core.ReceiveStream(func(ctx context.Context, r io.Reader) error {
				return storeInvoice(ctx, subject, file.Path, r)
			}), core.ReceiveOptions{})
		}
	}
},
```

- Up to 64 files are received at the same time, so that many small ones can be stored at once.
- With `Directories`, the user drops entire folders, and `file.Path` contains the folder. A large one arrives step by
  step, so `OnSelect` is called multiple times with at most 100 files each. Files like `.DS_Store` or `Thumbs.db` are
  left out. The file dialog of a browser offers either files or a folder, so use two buttons, whose options have
  different IDs. For `OnCompletion`, `core.PathOf(file)` returns the path.
- A file, which is neither received nor rejected within `DecideWithin`, 10 minutes by default, is rejected.
- `OnSelect` and its receivers do not run on the event loop of the window. Use `wnd.Post` or a state to show their results.
- Name, path, size and type are claimed by the browser. Check the permission of the subject and the content as usual.
- To store parts independently, for example with the multipart upload of S3, implement `core.FileReceiver` instead. Only
  a lost part is repeated then, and `core.ReceiveOptions` sets the size of the parts.

## What the user sees

A panel at the lower left shows the progress of all files and the reasons of the first 100 failures, and lets the user
cancel them. It appears for `wnd.ImportFiles` as well.

An upload does not depend on what is rendered. It goes on, while the user navigates within the application, and after an
interruption of the connection of up to 30 minutes. It ends, when the user cancels it, closes or reloads the page, logs in
or out, or when the server restarts. The browser asks the user before it closes the page.

The files always belong to the options, which the user has seen at the moment of the drop. It does not matter, if the view
has been rendered with another target in the meantime, e.g. because the user has opened another folder, not even with the
same `ID`. In the rare case that the server does not know these options anymore, e.g. after a long interruption, the
files are refused, and the user is asked to try it again.

The files are sent in parts of 16 MiB to `/api/nago/v1/transfer/`. See [Deployment](/docs/concepts/deployment/) for
the settings of a proxy.

## Constructors

| Constructor | Description |
|-------------|-------------|
| `func FileDropArea(content core.View, options core.ImportFilesOptions) TFileDropArea` | Creates an area, which imports the files dropped onto the content. |

## Methods

| Method | Description |
|--------|-------------|
| `Disabled(disabled bool) TFileDropArea` | Lets the browser ignore all files. Those, which are already on their way, are still transferred. |
| `Frame(frame Frame) TFileDropArea` | Sets the frame of the area. The content fills it. |
| `Label(label string) TFileDropArea` | Sets the text, which is shown over the content, while the user drags files. |

## Related

- [Drag and Drop Area](../dnd/), [Drag List](../drag_list/)
- Tutorials: [Upload Files](/docs/examples/tutorial-20-upload-file/), [Drive](/docs/examples/tutorial-76-drive/)
