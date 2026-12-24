// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// DesktopFile is a file or an empty folder on the computer of the user, see [Window.Pick].
type DesktopFile struct {
	// Path is the name of the file, including the folders, which the user has selected, e.g. "holiday/beach.jpg".
	Path     string
	MimeType string
	Modified time.Time
	// Dir marks an empty folder.
	Dir     bool
	Content []byte
	// Size is only used without a Content, for a file of any size, which consists of zeros.
	Size int64
}

func (f DesktopFile) size() int64 {
	if f.Content != nil {
		return int64(len(f.Content))
	}

	return f.Size
}

func (f DesktopFile) read(offset, length int64) io.Reader {
	if f.Content != nil {
		return bytes.NewReader(f.Content[offset : offset+length])
	}

	return io.LimitReader(zeros{}, length)
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// UploadStatus is what the browser knows about a file of an [Upload].
type UploadStatus struct {
	// State is "waiting" for the decision of the application, "receiving", "completing", "done", "skipped" or "failed".
	State string `json:"state"`
	// Offset is where the next part starts.
	Offset   int64 `json:"offset"`
	PartSize int64 `json:"partSize"`
	// Busy tells, that the application still works on the former part.
	Busy bool `json:"busy"`
	// Title and Message explain a failure to the user. They are empty for a canceled file.
	Title   string `json:"title"`
	Message string `json:"message"`
}

// Finished tells, whether nothing is going to happen anymore.
func (s UploadStatus) Finished() bool {
	return s.State == "done" || s.State == "skipped" || s.State == "failed"
}

// Upload are the files, which a user has picked or dropped at once, see [Window.Pick].
type Upload struct {
	w        *Window
	id       string
	revision proto.Uint
	token    string
	files    []DesktopFile
}

// Pick selects the files for the import with the given ID, like a user who picks them in the browser dialog or drops
// them onto an area of the window. See also [core.Window.ImportFiles]. The content of the files has not been sent yet,
// see [Upload.Send].
//
// The files belong to the area or dialog, which the window shows at this moment, no matter what is rendered afterward.
func (w *Window) Pick(id string, files ...DesktopFile) *Upload {
	w.t.Helper()

	u := w.NewUpload(id)
	u.Add(files...)
	return u
}

// NewUpload is like [Window.Pick], but the application knows nothing before the first [Upload.Add]. So it is like a
// browser, which still looks for the files of a dropped folder or has lost its connection. Without any files, Add only
// binds the upload to its area.
func (w *Window) NewUpload(id string) *Upload {
	return &Upload{w: w, id: id, revision: w.importRevision(id), token: string(proto.NewScopeID())}
}

// importRevision returns the revision of the area or of the dialog with the id, whichever is newer. It is zero for a
// component, which sends its files to the latest import with the id, see [core.AcceptFiles].
func (w *Window) importRevision(id string) proto.Uint {
	var revision proto.Uint
	for _, req := range w.Imports() {
		if string(req.ID) == id {
			revision = max(revision, req.Revision)
		}
	}

	walk(w.Tree(), nil, func(n Node) bool {
		if area, ok := n.Component.(*proto.FileDropArea); ok && string(area.Id) == id {
			revision = max(revision, area.Revision)
		}

		return true
	})

	return revision
}

// Token is the secret of the browser for its requests, which belong to these files.
func (u *Upload) Token() string {
	return u.token
}

// Add announces more files of the same selection, like the browser does with a large folder.
func (u *Upload) Add(files ...DesktopFile) {
	u.w.t.Helper()

	if status := u.TryAdd(files...); status != http.StatusOK {
		u.w.t.Fatalf("nagotest: the files are refused with status %d", status)
	}
}

// TryAdd is like [Upload.Add], but returns the HTTP status of the answer.
func (u *Upload) TryAdd(files ...DesktopFile) int {
	u.w.t.Helper()

	type file struct {
		ID       string `json:"id"`
		Path     string `json:"path"`
		Size     int64  `json:"size"`
		MimeType string `json:"type"`
		Modified int64  `json:"modified"`
		Dir      bool   `json:"dir"`
	}

	first := len(u.files)
	u.files = append(u.files, files...)
	announced := make([]file, 0, len(files))
	for i, f := range files {
		a := file{ID: strconv.Itoa(first + i), Path: f.Path, Size: f.size(), MimeType: f.MimeType, Dir: f.Dir}
		if !f.Modified.IsZero() {
			a.Modified = f.Modified.UnixMilli()
		}

		announced = append(announced, a)
	}

	status, _ := u.request("select", map[string]any{"scope": u.w.scopeID, "receiver": u.id, "revision": u.revision, "files": announced}, nil)
	return status
}

// Status returns what the browser knows about the file at the index in the order of the selection. It waits for the
// application, unless the file is finished or its next part is expected.
func (u *Upload) Status(file int) UploadStatus {
	u.w.t.Helper()

	deadline := time.Now().Add(SettleTimeout)
	for {
		status := u.Peek(file)
		if status.State != "waiting" && status.State != "completing" && !status.Busy {
			return status
		}

		if time.Now().After(deadline) {
			u.w.t.Fatalf("nagotest: the application is still busy with the file %q after %v: %+v", u.files[file].Path, SettleTimeout, status)
		}
	}
}

// Peek is like [Upload.Status], but waits only for a moment.
func (u *Upload) Peek(file int) UploadStatus {
	u.w.t.Helper()

	time.Sleep(5 * time.Millisecond)

	var res struct {
		Files []UploadStatus `json:"files"`
	}

	if status, err := u.request("status", map[string]any{"files": []string{strconv.Itoa(file)}}, &res); status != http.StatusOK {
		u.w.t.Fatalf("nagotest: cannot get the status of the file %q: %d %v", u.files[file].Path, status, err)
	}

	if len(res.Files) != 1 {
		u.w.t.Fatalf("nagotest: the file %q is unknown", u.files[file].Path)
	}

	return res.Files[0]
}

// Known tells, whether the application still knows the selection, thus it has neither ended by itself nor by a logout.
func (u *Upload) Known() bool {
	u.w.t.Helper()

	status, _ := u.request("status", map[string]any{"files": []string{}}, nil)
	return status == http.StatusOK
}

// SendPart sends the next part of the file and returns the new status.
func (u *Upload) SendPart(file int) UploadStatus {
	u.w.t.Helper()

	status := u.Status(file)
	if status.State != "receiving" {
		u.w.t.Fatalf("nagotest: no part of the file %q is expected: %+v", u.files[file].Path, status)
	}

	if code, err := u.part(file, status, -1); code != http.StatusOK {
		u.w.t.Fatalf("nagotest: cannot send a part of %q: %d %v", u.files[file].Path, code, err)
	}

	return u.Status(file)
}

// TrySendPart sends the next part of the file and returns the HTTP status of the answer or 0, if there is none. Unlike
// [Upload.SendPart], it does not wait for the application, so that it also sends a part, which is not expected.
func (u *Upload) TrySendPart(file int) int {
	u.w.t.Helper()

	code, _ := u.part(file, u.Peek(file), -1)
	return code
}

// LosePart sends the next part of the file, but the connection gets lost after n bytes of it. It returns the new
// status.
func (u *Upload) LosePart(file int, n int64) UploadStatus {
	u.w.t.Helper()

	status := u.Status(file)
	if code, err := u.part(file, status, n); err == nil {
		u.w.t.Fatalf("nagotest: the part of %q has been answered with %d", u.files[file].Path, code)
	}

	return u.Status(file)
}

var errConnectionLost = errors.New("nagotest: the connection is lost")

func (u *Upload) part(file int, status UploadStatus, lost int64) (int, error) {
	f := u.files[file]
	length := min(status.PartSize, f.size()-status.Offset)
	body := f.read(status.Offset, length)
	if lost >= 0 {
		body = io.MultiReader(io.LimitReader(body, lost), brokenReader{})
	}

	header := http.Header{}
	header.Set("Content-Type", "application/octet-stream")
	header.Set("X-Nago-Transfer", u.token)
	header.Set("X-Nago-File", strconv.Itoa(file))
	header.Set("X-Nago-Offset", strconv.FormatInt(status.Offset, 10))
	code, _, err := u.w.tr.post(u.w, core.TransferEndpoint+"part", header, body, length)
	return code, err
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) {
	return 0, errConnectionLost
}

// Send sends all files one after another, until each of them is finished. The window settles afterward. It does not
// fail for a refused file, see [Upload.Status].
func (u *Upload) Send() {
	u.w.t.Helper()

	start := time.Now()
	for i := range u.files {
		for status := u.Status(i); !status.Finished(); {
			status = u.SendPart(i)
		}
	}

	// the application receives the files outside the event loop, thus request a render to receive its effects
	u.w.dispatch(&proto.RootViewRenderingRequested{RID: u.w.nextRID()})
	u.w.Settle()
	u.w.observe("upload", u.id, start)
}

// Cancel aborts the files with the given indices, or all, like a user who presses the button of the browser.
func (u *Upload) Cancel(files ...int) {
	u.w.t.Helper()

	keys := make([]string, 0, len(files))
	for _, file := range files {
		keys = append(keys, strconv.Itoa(file))
	}

	if status, err := u.request("end", map[string]any{"token": u.token, "files": keys}, nil); status != http.StatusNoContent {
		u.w.t.Fatalf("nagotest: cannot cancel: %d %v", status, err)
	}
}

func (u *Upload) request(name string, req, res any) (int, error) {
	u.w.t.Helper()

	buf, err := json.Marshal(req)
	if err != nil {
		return 0, err
	}

	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("X-Nago-Transfer", u.token)
	status, body, err := u.w.tr.post(u.w, core.TransferEndpoint+name, header, bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		return status, err
	}

	if res != nil && status == http.StatusOK {
		if err := json.Unmarshal(body, res); err != nil {
			return status, fmt.Errorf("cannot decode the answer: %w", err)
		}
	}

	return status, nil
}
