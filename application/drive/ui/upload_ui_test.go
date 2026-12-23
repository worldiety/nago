// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uidrive_test

import (
	"bytes"
	"crypto/sha3"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/drive"
	cfgdrive "go.wdy.de/nago/application/drive/cfg"
	uidrive "go.wdy.de/nago/application/drive/ui"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
)

// driveApp shows a global drive. The options are those of the component.
type driveApp struct {
	t    *testing.T
	app  *nagotest.App
	uc   drive.UseCases
	root drive.FID
}

func newDriveApp(t *testing.T, mode drive.PutOptions, options ...core.ImportFilesOptions) *driveApp {
	t.Helper()

	d := &driveApp{t: t}
	d.app = nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.driveuploadtest")
		option.MustZero(cfg.StandardSystems())
		d.uc = option.Must(cfgdrive.Enable(cfg)).UseCases
		d.root = option.Must(d.uc.OpenDrive(user.SU(), drive.OpenDriveOptions{
			Namespace: drive.NamespaceGlobal,
			Create:    true,
			Mode:      mode.Mode,
		})).Root

		cfg.RootView(".", func(wnd core.Window) core.View {
			current := core.AutoState[drive.FID](wnd).Init(func() drive.FID { return d.root })
			view := uidrive.Drive(current)
			for _, opts := range options {
				view = view.ImportFilesOptions(opts)
			}

			return ui.VStack(view, alert.BannerMessages(wnd))
		})
	})

	return d
}

// area returns the drop area of the window.
func (d *driveApp) area(w *nagotest.Window) *proto.FileDropArea {
	d.t.Helper()

	return w.Find(nagotest.Where("the drop area", func(n nagotest.Node) bool {
		_, ok := n.Component.(*proto.FileDropArea)
		return ok
	})).Node().Component.(*proto.FileDropArea)
}

// tree lists all files with the number of their versions.
func (d *driveApp) tree() map[string]int {
	d.t.Helper()

	res := map[string]int{}
	if err := d.uc.WalkDir(user.SU(), d.root, func(fid drive.FID, file drive.File, err error) error {
		if err != nil || fid == d.root {
			return err
		}

		name := option.Must(file.AbsolutePath())
		if file.IsDir() {
			name += "/"
		}

		res[name] = len(file.Versions())
		return nil
	}); err != nil {
		d.t.Fatal(err)
	}

	return res
}

func (d *driveApp) expect(want string) {
	d.t.Helper()

	var got []string
	for name, versions := range d.tree() {
		if strings.HasSuffix(name, "/") {
			got = append(got, name)
		} else {
			got = append(got, fmt.Sprintf("%s:%d", name, versions))
		}
	}

	slices.Sort(got)
	if got := strings.Join(got, " "); got != want {
		d.t.Fatalf("unexpected files\n got: %s\nwant: %s", got, want)
	}
}

func states(u *nagotest.Upload, count int) []string {
	res := make([]string, count)
	for i := range res {
		res[i] = u.Status(i).State
	}

	return res
}

// The user drops an entire folder, which is stored with all of its folders and files, and drops it once more after a
// few changes: only those are transferred.
func TestDropAFolder(t *testing.T) {
	t.Parallel()

	d := newDriveApp(t, drive.PutOptions{Mode: drive.OtherRead | drive.OtherWrite})
	w := d.app.Open(t, nil, ".")
	area := d.area(w)
	if !area.Multiple || !area.Directories || area.MaxBytes != 0 || area.Label != "Hier ablegen, um in „Meine Dateien“ hochzuladen" {
		t.Fatalf("unexpected drop area: %+v", area)
	}

	day := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	var image1x1 bytes.Buffer
	option.MustZero(png.Encode(&image1x1, image.NewGray(image.Rect(0, 0, 1, 1))))
	// more than a single part
	photo := append(image1x1.Bytes(), make([]byte, 17<<20)...)
	files := []nagotest.DesktopFile{
		{Path: "holiday/beach.png", Content: photo, Modified: day, MimeType: "image/png"},
		{Path: "holiday/2026/notes.txt", Content: []byte("hello"), Modified: day},
		{Path: "holiday/2026/empty.txt", Modified: day},
		{Path: "holiday/2025", Dir: true},
		{Path: "readme.md", Content: []byte("# hi"), Modified: day},
		{Path: "holiday/bad?.txt", Content: []byte("x"), Modified: day},
	}
	u := w.Pick(string(area.Id), files...)
	u.Send()
	if got := states(u, len(files)); !slices.Equal(got, []string{"done", "done", "done", "skipped", "done", "failed"}) {
		t.Fatalf("unexpected states: %v", got)
	}

	if s := u.Status(5); s.Title != "Dieser Name ist nicht möglich" || !strings.Contains(s.Message, "„bad?.txt“") {
		t.Fatalf("the user must know the reason: %+v", s)
	}

	const all = "holiday/ holiday/2025/ holiday/2026/ holiday/2026/empty.txt:1 holiday/2026/notes.txt:1 holiday/beach.png:1 readme.md:1"
	d.expect(all)
	w.WaitFor(nagotest.Text("holiday"), 5*time.Second)
	w.Find(nagotest.Text("readme.md")).Exactly(1)

	beach := d.find("holiday", "beach.png")
	info := beach.FileInfo.Unwrap()
	sum := sha3.Sum256(photo)
	if info.Size != int64(len(photo)) || info.MimeType != "image/png" || string(info.Sha3H256) != hex.EncodeToString(sum[:]) || int64(info.Modified) != day.UnixMilli() {
		t.Fatalf("unexpected info: %+v", info)
	}

	stored := option.Must(d.uc.Get(user.SU(), beach.ID, "")).Unwrap()
	var content bytes.Buffer
	option.Must(stored.Transfer(&content))
	if !bytes.Equal(content.Bytes(), photo) {
		t.Fatal("the content has changed")
	}

	// the same size, but a later date
	files[1].Modified = day.Add(time.Second)
	u = w.Pick(string(area.Id), files[:5]...)
	u.Send()
	if got := states(u, 5); !slices.Equal(got, []string{"skipped", "done", "skipped", "skipped", "skipped"}) {
		t.Fatalf("unexpected states: %v", got)
	}

	d.expect(strings.Replace(all, "notes.txt:1", "notes.txt:2", 1))
}

// The view shows the new files, although nobody but the upload has caused a rendering.
func TestUploadBecomesVisible(t *testing.T) {
	t.Parallel()

	d := newDriveApp(t, drive.PutOptions{Mode: drive.OtherRead | drive.OtherWrite})
	w := d.app.Open(t, nil, ".")
	u := w.Pick(string(d.area(w).Id), nagotest.DesktopFile{Path: "a.txt", Size: 5}, nagotest.DesktopFile{Path: "b.txt", Size: 5})
	for i, name := range []string{"a.txt", "b.txt"} {
		u.Status(i)
		u.SendPart(i)
		w.WaitFor(nagotest.Text(name), 10*time.Second)
	}
}

// find returns the file with the path below the root.
func (d *driveApp) find(path ...string) drive.File {
	d.t.Helper()

	file := option.Must(d.uc.Stat(user.SU(), d.root)).Unwrap()
	for _, name := range path {
		file = option.Must(file.EntryByName(name)).Unwrap()
	}

	return file
}

// Files, which are on their way, still belong to the folder, onto which the user has dropped them.
func TestUploadKeepsItsFolder(t *testing.T) {
	t.Parallel()

	d := newDriveApp(t, drive.PutOptions{Mode: drive.OtherRead | drive.OtherWrite})
	option.Must(d.uc.MkDir(user.SU(), d.root, "photos", drive.MkDirOptions{}))
	w := d.app.Open(t, nil, ".")
	u := w.Pick(string(d.area(w).Id), nagotest.DesktopFile{Path: "a.txt", Size: 5})
	u.Status(0)

	w.Click(w.Find(nagotest.Text("photos")))
	if area := d.area(w); area.Label != "Hier ablegen, um in „photos“ hochzuladen" {
		t.Fatalf("unexpected drop area: %+v", area)
	}

	w.Pick(string(d.area(w).Id), nagotest.DesktopFile{Path: "b.txt", Size: 5}).Send()
	u.Send()
	d.expect("a.txt:1 photos/ photos/b.txt:1")
}

// The buttons work without dropping anything, because the browser opens a dialog for either files or a folder.
func TestUploadByButton(t *testing.T) {
	t.Parallel()

	d := newDriveApp(t, drive.PutOptions{Mode: drive.OtherRead | drive.OtherWrite})
	w := d.app.Open(t, nil, ".")
	for _, tc := range []struct {
		button string
		path   string
		folder bool
	}{
		{"Datei hochladen", "a.txt", false},
		{"Ordner hochladen", "docs/b.txt", true},
	} {
		w.Click(w.Find(nagotest.Text(tc.button)))
		imports := w.Imports()
		last := imports[len(imports)-1]
		if bool(last.Directories) != tc.folder || !last.Multiple {
			t.Fatalf("unexpected import: %+v", last)
		}

		w.Pick(string(last.ID), nagotest.DesktopFile{Path: tc.path, Size: 5}).Send()
	}

	d.expect("a.txt:1 docs/ docs/b.txt:1")
}

// Nobody can upload anything into a folder of others, and nothing of it is transferred.
func TestUploadRequiresPermission(t *testing.T) {
	t.Parallel()

	d := newDriveApp(t, drive.PutOptions{Mode: drive.OtherRead | drive.OtherWrite})
	private := option.Must(d.uc.MkDir(user.SU(), d.root, "locked", drive.MkDirOptions{Mode: drive.OtherRead}))
	option.MustZero(d.uc.Put(user.SU(), d.root, "taken", strings.NewReader("x"), drive.PutOptions{}))
	option.MustZero(d.uc.Put(user.SU(), private.ID, "a.txt", strings.NewReader("x"), drive.PutOptions{Mode: drive.OtherRead}))

	w := d.app.Open(t, nil, ".")
	files := []nagotest.DesktopFile{
		{Path: "locked/a.txt", Size: 5},
		{Path: "locked/new/a.txt", Size: 5},
		{Path: "taken/a.txt", Size: 5},
		{Path: "ok.txt", Size: 5},
	}
	u := w.Pick(string(d.area(w).Id), files...)
	if s := u.Status(1); s.State != "failed" || s.Title != "Zugriff verweigert" {
		t.Fatalf("unexpected status: %+v", s)
	}

	if s := u.Status(2); s.State != "failed" || s.Title == "" {
		t.Fatalf("a file is not a folder: %+v", s)
	}

	u.Send()
	if got := states(u, len(files)); !slices.Equal(got, []string{"failed", "failed", "failed", "done"}) {
		t.Fatalf("unexpected states: %v", got)
	}

	d.expect("locked/ locked/a.txt:1 ok.txt:1 taken:1")

	w.Click(w.Find(nagotest.Text("locked")))
	if area := d.area(w); area.ScopeID != "" {
		t.Fatalf("the drop area must be disabled: %+v", area)
	}
}

// An application, which looks at each file by itself, still gets it.
func TestUploadWithOnCompletion(t *testing.T) {
	t.Parallel()

	var got string
	d := newDriveApp(t, drive.PutOptions{Mode: drive.OtherRead | drive.OtherWrite}, core.ImportFilesOptions{
		MaxBytes: 100,
		OnCompletion: func(files []core.File) {
			r := option.Must(files[0].Open())
			defer r.Close()
			got = files[0].Name() + " " + string(option.Must(io.ReadAll(r)))
		},
	})
	w := d.app.Open(t, nil, ".")
	area := d.area(w)
	if area.Multiple || area.Directories || area.MaxBytes != 100 {
		t.Fatalf("unexpected drop area: %+v", area)
	}

	w.FindAll(nagotest.Text("Ordner hochladen")).None()
	w.Upload(string(area.Id), nagotest.File("a.txt", []byte("hello")))
	w.WaitFor(nagotest.Text("Die Datei a.txt wurde erfolgreich hochgeladen."), 5*time.Second)
	d.expect("a.txt:1")
	if got != "a.txt hello" {
		t.Fatalf("unexpected content: %q", got)
	}
}
