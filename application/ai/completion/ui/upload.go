// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/session"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/xstrings"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
)

// maxUploadBytes caps the size of a single user-attached file.
const maxUploadBytes = 32 * 1024 * 1024

// maxInlineUploadTextBytes caps an inlined text attachment, like the text a file-providing tool injects, so that a
// single attachment cannot blow the context window of the model.
const maxInlineUploadTextBytes = 256 * 1024

// Attachment is a file the user attached to a message, see [ChatOptions.OnAttach].
type Attachment struct {
	Name string
	Mime file.Type
	Data []byte

	// Owner is the conversation the file is attached to: the id of its session, or [file.TransientOwner] for a
	// chat without history, which has no session. A tool finds the session of its run with [session.IDOf], and
	// an application deletes what it keeps with the session, see the OnSessionDelete of the AI management.
	Owner file.Owner
}

// OnAttach takes over an attachment before the built-in handling, e.g. a workbook which the application stores
// itself and its tools work on. It runs on the background goroutine of the submit. With handled, content becomes
// part of the user turn, e.g. a text block telling the model the id of the stored file. Without, the built-in
// handling applies, which accepts images, PDFs and text only. An error is shown to the user and aborts the turn.
type OnAttach func(subject auth.Subject, attachment Attachment) (content []completion.Content, handled bool, err error)

// stagedFile is a file the user picked but has not sent yet. The raw bytes are held in memory until the next
// submit turns them into message content.
type stagedFile struct {
	Name string
	Mime file.Type
	Data []byte
	// pick identifies the file among the staged ones, because the same file may be picked twice
	pick string
	// receiving tells, that Data is still on its way
	receiving bool
}

// attachOptions let the user pick or drop files, which are attached to the next message. A file is staged at once, so
// that the user sees it and nothing is sent without it, but its content follows, see [stagedFile.receiving]. It is only
// wired when [ChatOptions.FileUpload] is set and the provider exposes a Files capability. A check, if any, refuses a
// file right after it has arrived, e.g. a type the model cannot read; it runs on a goroutine of its own, because it
// may ask the provider. The send must check it again, see [buildUploadContent].
//
// If the user opens another conversation meanwhile, nothing is staged anymore, thus the content is dropped.
func attachOptions(wnd core.Window, staged *core.State[[]stagedFile], check func(sf stagedFile) error) core.ImportFilesOptions {
	return core.ImportFilesOptions{
		ID:       staged.ID() + "-attach",
		Multiple: true,
		MaxBytes: maxUploadBytes,
		OnSelect: func(files []core.SelectedFile) {
			picked := make([]stagedFile, 0, len(files))
			for _, f := range files {
				picked = append(picked, stagedFile{Name: f.Name, Mime: detectUploadMime(f.Name, f.MimeType), pick: f.ID, receiving: true})
			}

			wnd.Post(func() {
				staged.Set(append(slices.Clone(staged.Get()), picked...))
			})

			for i, f := range files {
				r := &attachmentReceiver{wnd: wnd, staged: staged, check: check, file: picked[i]}
				if err := f.Receive(r, core.ReceiveOptions{NeedsWindow: true}); err != nil {
					r.Abort(err)
				}
			}
		},
	}
}

// attachmentReceiver keeps the content of a staged file in memory.
type attachmentReceiver struct {
	wnd    core.Window
	staged *core.State[[]stagedFile]
	check  func(sf stagedFile) error
	file   stagedFile
}

func (r *attachmentReceiver) Part(_ context.Context, offset int64, src io.Reader) error {
	// a part comes again, if the connection got lost
	buf := bytes.NewBuffer(r.file.Data[:offset])
	_, err := buf.ReadFrom(src)
	r.file.Data = buf.Bytes()
	return err
}

func (r *attachmentReceiver) Complete(context.Context) error {
	r.file.receiving = false
	r.wnd.Post(func() {
		files := slices.Clone(r.staged.Get())
		if idx := indexStaged(files, r.file); idx >= 0 {
			files[idx] = r.file
			r.staged.Set(files)
		}
	})

	if r.check != nil {
		go func() {
			if err := r.check(r.file); err != nil {
				r.wnd.Post(func() { refuseStaged(r.wnd, r.staged, r.file, err) })
			}
		}()
	}

	return nil
}

// Abort takes back the file. The browser tells the reason.
func (r *attachmentReceiver) Abort(error) {
	r.wnd.Post(func() { removeStaged(r.staged, r.file) })
}

// attachButton opens the file dialog of the browser. Unlike dropping the files, it works everywhere.
func attachButton(wnd core.Window, options core.ImportFilesOptions, disabled bool) core.View {
	return ui.SecondaryButton(func() { wnd.ImportFiles(options) }).
		PreIcon(icons.Upload).
		AccessibilityLabel("Datei anhängen").
		Title("Datei").
		Enabled(!disabled)
}

// receivingStaged tells, whether the content of a staged file is still on its way.
func receivingStaged(files []stagedFile) bool {
	return slices.ContainsFunc(files, func(sf stagedFile) bool { return sf.receiving })
}

func indexStaged(files []stagedFile, sf stagedFile) int {
	return slices.IndexFunc(files, func(other stagedFile) bool { return other.pick == sf.pick })
}

// removeStaged returns false, if the file is not staged anymore.
func removeStaged(staged *core.State[[]stagedFile], sf stagedFile) bool {
	files := staged.Get()
	idx := indexStaged(files, sf)
	if idx < 0 {
		return false
	}

	staged.Set(slices.Delete(slices.Clone(files), idx, idx+1))
	return true
}

// refuseStaged takes back a staged file, which the check has refused, and tells the user why. If the file is not staged
// anymore, the user has removed it or sent it meanwhile, then the send refuses it with the same reason.
func refuseStaged(wnd core.Window, staged *core.State[[]stagedFile], sf stagedFile, reason error) {
	if removeStaged(staged, sf) {
		alert.ShowBannerError(wnd, reason)
	}
}

// stagedChips renders the currently staged (not yet sent) files as removable chips.
func stagedChips(wnd core.Window, staged *core.State[[]stagedFile], disabled bool) core.View {
	files := staged.Get()
	if len(files) == 0 {
		return nil
	}

	chips := make([]core.View, 0, len(files))
	for _, f := range files {
		label := fmt.Sprintf("%s (%s)", shortName(f.Name, maxChipName), xstrings.FormatByteSize(wnd.Locale(), int64(len(f.Data)), 1))
		if f.receiving {
			label = shortName(f.Name, maxChipName) + " wird übertragen …"
		}

		chips = append(chips, ui.HStack(
			ui.Text(label).Font(ui.Small),
			// the browser itself cancels a file, which is still on its way
			ui.If(!f.receiving, ui.TertiaryButton(func() {
				removeStaged(staged, f)
			}).PreIcon(icons.Close).AccessibilityLabel("Entfernen").Enabled(!disabled)),
		).Gap(ui.L4).Alignment(ui.Center).
			BackgroundColor(ui.M3).
			Border(ui.Border{}.Radius(ui.L8)).
			Padding(ui.Padding{}.Horizontal(ui.L8).Vertical(ui.L4)))
	}

	// many files wrap into further rows instead of being clipped
	return ui.HStack(chips...).Gap(ui.L4).Wrap(true).FullWidth().Alignment(ui.Leading)
}

// uploadTarget is where a chat uploads the files of its user turns: the files of its provider, the identity of
// that provider, which marks the uploaded files, see [completion.Source.Provider], and the media types, which the
// model reads, see [completion.MediaOf].
type uploadTarget struct {
	files    provider.Files
	provider provider.ID
	accepted []file.Type
}

// checkUpload tells, whether a staged file can be attached without help of an [OnAttach]: text is always
// inlined, media must be a type the model reads, which a provider with files must take.
func (t uploadTarget) checkUpload(sf stagedFile) error {
	if slices.Contains(t.accepted, sf.Mime) {
		if t.files == nil {
			return std.NewLocalizedError("Datei kann nicht angehängt werden", fmt.Sprintf("%q kann nicht angehängt werden, weil der KI-Anbieter keine Dateien annimmt.", sf.Name))
		}

		return nil
	}

	if file.IsText(sf.Mime) || isProbablyText(sf.Data) {
		return nil
	}

	return std.NewLocalizedError("Dateityp wird nicht unterstützt", fmt.Sprintf("%q ist %s. Das gewählte Modell liest als Anhang nur %s.", sf.Name, mediaName(sf.Mime), mediaNames(t.accepted)))
}

// buildUploadContent turns the staged files into leading message content blocks for the next user turn. Media,
// which the model reads, is uploaded to the provider and referenced by file id (bytes travel once); text files
// are inlined so the model can read them directly. Other files are rejected with an error. It runs on the
// background submit goroutine.
func buildUploadContent(subject auth.Subject, target uploadTarget, owner file.Owner, staged []stagedFile, onAttach OnAttach) ([]completion.Content, error) {
	var content []completion.Content
	for _, sf := range staged {
		if onAttach != nil {
			taken, handled, err := onAttach(subject, Attachment{Name: sf.Name, Mime: sf.Mime, Data: sf.Data, Owner: owner})
			if err != nil {
				return nil, err
			}

			if handled {
				content = append(content, taken...)
				continue
			}
		}

		if err := target.checkUpload(sf); err != nil {
			return nil, err
		}

		if slices.Contains(target.accepted, sf.Mime) {
			data := sf.Data
			uploaded, err := target.files.Put(subject, file.CreateOptions{
				Name:     sf.Name,
				MimeType: sf.Mime,
				// no purpose: the provider takes its own, e.g. user_data at OpenAI and assistants at Azure OpenAI
				Owner: owner,
				Open: func() (io.ReadCloser, error) {
					return io.NopCloser(bytes.NewReader(data)), nil
				},
			})
			if err != nil {
				return nil, fmt.Errorf("Upload von %q: %w", sf.Name, err)
			}
			content = append(content, completion.Media{
				MimeType: sf.Mime,
				Name:     sf.Name,
				Source:   completion.Source{FileID: option.Some(uploaded.ID), Provider: string(target.provider)},
			})
			continue
		}

		// Text files are inlined directly (no upload needed, works with every provider), checkUpload let only
		// text pass.
		content = append(content, inlineText(sf))
	}

	return content, nil
}

// inlineText is the text, which stands in for a text file, e.g. a CSV or an SVG: the model reads its content,
// at most maxInlineUploadTextBytes of it, the user sees the file, see [completion.Text.Attachment].
func inlineText(sf stagedFile) completion.Text {
	data := truncateUTF8(sf.Data, maxInlineUploadTextBytes)
	var sb strings.Builder
	sb.WriteString("--- Datei: ")
	sb.WriteString(sf.Name)
	sb.WriteString(" ---\n")
	start := sb.Len()
	sb.Write(data)
	end := sb.Len()
	truncated := len(data) < len(sf.Data)
	if truncated {
		fmt.Fprintf(&sb, "\n--- gekürzt: nur die ersten %d KB von %d KB ---", len(data)/1024, len(sf.Data)/1024)
	}

	return completion.Text{
		Text:    sb.String(),
		Display: "📎 " + sf.Name,
		Attachment: completion.TextAttachment{
			Name:      sf.Name,
			MimeType:  sf.Mime,
			Start:     start,
			End:       end,
			Truncated: truncated,
		},
	}
}

// optimisticContent is what the bubble of the user shows of the attached files, until the turn is stored: the
// content of the files as it is, because they are uploaded only by the turn, see buildUploadContent.
func optimisticContent(staged []stagedFile) []completion.Content {
	content := make([]completion.Content, 0, len(staged))
	for _, sf := range staged {
		if file.IsText(sf.Mime) || (!isMedia(sf.Mime) && isProbablyText(sf.Data)) {
			content = append(content, inlineText(sf))
			continue
		}

		content = append(content, completion.Media{MimeType: sf.Mime, Name: sf.Name, Source: completion.Source{Data: sf.Data}})
	}

	return content
}

// isMedia tells, whether a type is an image or a document, which a model may read as an attachment.
func isMedia(t file.Type) bool {
	switch t {
	case file.PNG, file.JPEG, file.GIF, file.WEBP, file.PDF, file.DOCX, file.XLSX, file.PPTX:
		return true
	default:
		return false
	}
}

// mediaNames lists the media types for the user, e.g. "PNG, JPEG oder PDF", or "keine Dateien".
func mediaNames(types []file.Type) string {
	if len(types) == 0 {
		return "keine Dateien"
	}

	names := make([]string, 0, len(types))
	for _, t := range types {
		if name := mediaName(t); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	if len(names) == 1 {
		return names[0]
	}

	return strings.Join(names[:len(names)-1], ", ") + " oder " + names[len(names)-1]
}

// mediaName names a media type for the user.
func mediaName(t file.Type) string {
	switch t {
	case file.PNG:
		return "PNG"
	case file.JPEG:
		return "JPEG"
	case file.GIF:
		return "GIF"
	case file.WEBP:
		return "WEBP"
	case file.PDF:
		return "PDF"
	case file.DOCX:
		return "Word"
	case file.XLSX:
		return "Excel"
	case file.PPTX:
		return "PowerPoint"
	default:
		return string(t)
	}
}

// maxChipName is the number of characters of a file name, which a chip shows at most.
const maxChipName = 32

// shortName shortens a long file name in the middle, so that its extension stays visible.
func shortName(name string, limit int) string {
	runes := []rune(name)
	if len(runes) <= limit {
		return name
	}

	tail := limit / 3
	return string(runes[:limit-tail-1]) + "…" + string(runes[len(runes)-tail:])
}

// uploadOwner returns the owner of the files a chat uploads: its session, or the transient owner for a chat
// without History, whose files are deleted a day later.
func uploadOwner(sid session.ID) file.Owner {
	if sid == "" {
		return file.TransientOwner
	}

	return file.Owner(sid)
}

// truncateUTF8 cuts data to at most limit bytes, without splitting a rune.
func truncateUTF8(data []byte, limit int) []byte {
	if len(data) <= limit {
		return data
	}

	n := limit
	for n > 0 && !utf8.RuneStart(data[n]) {
		n--
	}

	return data[:n]
}

// detectUploadMime maps a browser-reported mime string (or the filename extension as fallback) to a
// [file.Type], preferring the canonical media types a model may read as an attachment.
func detectUploadMime(name, browserMime string) file.Type {
	if i := strings.IndexByte(browserMime, ';'); i >= 0 {
		browserMime = strings.TrimSpace(browserMime[:i])
	}

	switch file.Type(browserMime) {
	case file.PNG, file.JPEG, file.GIF, file.WEBP, file.PDF, file.DOCX, file.XLSX, file.PPTX:
		return file.Type(browserMime)
	}
	if browserMime != "" && file.IsText(file.Type(browserMime)) {
		return file.Type(browserMime)
	}

	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".png"):
		return file.PNG
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return file.JPEG
	case strings.HasSuffix(lower, ".gif"):
		return file.GIF
	case strings.HasSuffix(lower, ".webp"):
		return file.WEBP
	case strings.HasSuffix(lower, ".pdf"):
		return file.PDF
	case strings.HasSuffix(lower, ".docx"):
		return file.DOCX
	case strings.HasSuffix(lower, ".xlsx"):
		return file.XLSX
	case strings.HasSuffix(lower, ".pptx"):
		return file.PPTX
	}

	if browserMime != "" {
		return file.Type(browserMime)
	}
	return file.Binary
}

// isProbablyText reports whether data looks like UTF-8 text (no NUL bytes, valid rune sequence) so it can be
// safely inlined into a prompt.
func isProbablyText(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	return utf8.Valid(data)
}
