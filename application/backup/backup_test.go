// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package backup_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.wdy.de/nago/application/backup"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/blob/tdb"
)

var local = []string{".masterkey", "tmp", "adm"}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	buf, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}

	return string(buf)
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

// app is the data directory of an application with an open tdb and its backup use cases.
type app struct {
	dir      string
	db       *tdb.DB
	uc       backup.UseCases
	restarts int
}

func openApp(t *testing.T, dir, id string) *app {
	t.Helper()
	db, err := tdb.Open(filepath.Join(dir, "tdb"))
	if err != nil {
		t.Fatal(err)
	}

	a := &app{dir: dir, db: db}
	t.Cleanup(func() { _ = a.db.Close() })
	a.uc = backup.NewUseCases(backup.Settings{
		DataDir:     dir,
		Application: id,
		Local:       local,
		Sources: func() ([]backup.Source, error) {
			return []backup.Source{
				{Dir: "tdb", Copy: func(ctx context.Context, add backup.AddFunc) error { return a.db.Backup(add) }},
				{Dir: "files", Copy: backup.CopyDir(filepath.Join(dir, "files"), func(name string) bool {
					return strings.HasSuffix(name, ".tmp")
				})},
			}, nil
		},
		Restart: func() { a.restarts++ },
	}, nil, nil)

	return a
}

func (a *app) backup(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := a.uc.Backup(context.Background(), user.SU(), &buf); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func zipNames(t *testing.T, zipped []byte) []string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}

	slices.Sort(names)
	return names
}

func value(t *testing.T, db *tdb.DB, bucket, key string) string {
	t.Helper()
	opt := db.Get(bucket, key)
	if opt.IsNone() {
		return ""
	}

	r := opt.Unwrap()
	defer r.Close()
	buf, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}

	return string(buf)
}

// TestBackupAndRestore: a backup contains the files of the data directory except the local ones and the temporary
// files of the file stores. A restore of it into another application unpacks it beside the data and leaves the data
// unchanged, until ApplyRestore has restarted and the start has moved it into place. The local entries stay, the
// former data is gone after Finish.
func TestBackupAndRestore(t *testing.T) {
	src := openApp(t, t.TempDir(), "app.src")
	for _, kv := range [][2]string{{"a", "1"}, {"b", "2"}} {
		if err := src.db.Set("bucket", kv[0], []byte(kv[1])); err != nil {
			t.Fatal(err)
		}
	}

	writeFile(t, filepath.Join(src.dir, "files", "images", "abc"), "image")
	writeFile(t, filepath.Join(src.dir, "files", "images", "def.tmp"), "partial")
	writeFile(t, filepath.Join(src.dir, "log", "a.txt"), "log of src")
	writeFile(t, filepath.Join(src.dir, ".masterkey"), "key of src")
	writeFile(t, filepath.Join(src.dir, "tmp", "upload"), "tmp")
	writeFile(t, filepath.Join(src.dir, "adm", "once-after-cfg", "cmd.json"), "{}")
	writeFile(t, filepath.Join(src.dir, "restore", "leftover"), "x")

	zipped := src.backup(t)
	want := []string{"data/files/images/abc", "data/log/a.txt", "data/tdb/data.tdb", "data/tdb/tdb.wal", "nago-backup.json"}
	if got := zipNames(t, zipped); !slices.Equal(got, want) {
		t.Fatalf("entries of the backup:\n\t%q\nwant\n\t%q", got, want)
	}

	dstDir := t.TempDir()
	dst := openApp(t, dstDir, "app.dst")
	if err := dst.db.Set("bucket", "old", []byte("old")); err != nil {
		t.Fatal(err)
	}

	writeFile(t, filepath.Join(dstDir, "files", "images", "old"), "old image")
	writeFile(t, filepath.Join(dstDir, "log", "b.txt"), "log of dst")
	writeFile(t, filepath.Join(dstDir, ".masterkey"), "key of dst")
	writeFile(t, filepath.Join(dstDir, "tmp", "keep"), "tmp of dst")

	// a reader without random access is copied first
	staged, err := dst.uc.Restore(context.Background(), user.SU(), io.MultiReader(bytes.NewReader(zipped)))
	if err != nil {
		t.Fatal(err)
	}

	if !staged.OtherApplication || staged.Manifest.Application != "app.src" || staged.Manifest.Files != 4 {
		t.Fatalf("staged: %+v", staged)
	}

	if opt, err := dst.uc.FindStaged(user.SU()); err != nil || opt.IsNone() || opt.Unwrap() != staged {
		t.Fatalf("FindStaged: %v %v", opt, err)
	}

	if matches, _ := filepath.Glob(filepath.Join(dstDir, "restore", "upload-*")); len(matches) != 0 {
		t.Fatalf("copy of the upload left: %v", matches)
	}

	if err := dst.uc.ApplyRestore(user.SU()); err != nil {
		t.Fatal(err)
	}

	if dst.restarts != 1 {
		t.Fatalf("restarts: %d", dst.restarts)
	}

	if !exists(filepath.Join(dstDir, "files", "images", "old")) || value(t, dst.db, "bucket", "old") != "old" {
		t.Fatal("the data changed before the start")
	}

	if _, err := dst.uc.Restore(context.Background(), user.SU(), bytes.NewReader(zipped)); !errors.Is(err, backup.ErrRestorePending) {
		t.Fatalf("restore while one is pending: %v", err)
	}

	// the start
	if err := dst.db.Close(); err != nil {
		t.Fatal(err)
	}

	applied, err := backup.ApplyPending(dstDir, local)
	if err != nil || !applied {
		t.Fatalf("ApplyPending: %v %v", applied, err)
	}

	if dst.db, err = tdb.Open(filepath.Join(dstDir, "tdb")); err != nil {
		t.Fatal(err)
	}

	if value(t, dst.db, "bucket", "a") != "1" || value(t, dst.db, "bucket", "b") != "2" || value(t, dst.db, "bucket", "old") != "" {
		t.Fatal("tdb not restored")
	}

	if readFile(t, filepath.Join(dstDir, "files", "images", "abc")) != "image" || exists(filepath.Join(dstDir, "files", "images", "old")) {
		t.Fatal("files not restored")
	}

	if readFile(t, filepath.Join(dstDir, "log", "a.txt")) != "log of src" || exists(filepath.Join(dstDir, "log", "b.txt")) {
		t.Fatal("other files not restored")
	}

	if readFile(t, filepath.Join(dstDir, ".masterkey")) != "key of dst" || readFile(t, filepath.Join(dstDir, "tmp", "keep")) != "tmp of dst" {
		t.Fatal("local entries not kept")
	}

	if !exists(filepath.Join(dstDir, "restore", "previous", "files", "images", "old")) {
		t.Fatal("the former data is not kept until the start has finished")
	}

	backup.Finish(dstDir)
	deadline := time.Now().Add(10 * time.Second)
	for {
		entries, err := os.ReadDir(filepath.Join(dstDir, "restore"))
		if err != nil {
			t.Fatal(err)
		}

		if len(entries) == 0 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("restore directory not cleaned up: %v", entries)
		}

		time.Sleep(10 * time.Millisecond)
	}

	if applied, err := backup.ApplyPending(dstDir, local); err != nil || applied {
		t.Fatalf("second ApplyPending: %v %v", applied, err)
	}
}

// TestDiscardRestore removes the unpacked backup and leaves the data unchanged.
func TestDiscardRestore(t *testing.T) {
	src := openApp(t, t.TempDir(), "app")
	writeFile(t, filepath.Join(src.dir, "log", "a.txt"), "a")
	zipped := src.backup(t)

	dst := openApp(t, t.TempDir(), "app")
	staged, err := dst.uc.Restore(context.Background(), user.SU(), bytes.NewReader(zipped))
	if err != nil {
		t.Fatal(err)
	}

	if staged.OtherApplication {
		t.Fatal("same application")
	}

	if err := dst.uc.DiscardRestore(user.SU()); err != nil {
		t.Fatal(err)
	}

	if opt, err := dst.uc.FindStaged(user.SU()); err != nil || opt.IsSome() {
		t.Fatalf("FindStaged after discard: %v %v", opt, err)
	}

	if exists(filepath.Join(dst.dir, "restore", "staging")) {
		t.Fatal("staging left")
	}

	if err := dst.uc.ApplyRestore(user.SU()); !errors.Is(err, backup.ErrNothingStaged) {
		t.Fatalf("apply without a backup: %v", err)
	}
}

type entry struct {
	name    string
	content string
	mode    os.FileMode
}

func zipOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(0600)
		if e.mode != 0 {
			h.SetMode(e.mode)
		}

		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

const manifest = `{"format":"nago-backup","version":2,"application":"app","files":10,"bytes":1000}`

// TestRestoreRejects: a backup of the former format, a zip without a manifest, a newer format and entries, which
// would leave the staging directory or are no regular files, fail and leave nothing behind.
func TestRestoreRejects(t *testing.T) {
	cases := []struct {
		name    string
		zipped  []byte
		wantErr error
	}{
		{"former format", zipOf(t, entry{name: "index.json", content: "{}"}, entry{name: "data/1", content: "x"}), backup.ErrFormerFormat},
		{"no manifest", zipOf(t, entry{name: "readme.txt", content: "x"}), backup.ErrNoBackup},
		{"no zip", []byte("no zip at all"), backup.ErrNoBackup},
		{"other format", zipOf(t, entry{name: "nago-backup.json", content: `{"format":"other","version":2}`}), backup.ErrNoBackup},
		{"newer format", zipOf(t, entry{name: "nago-backup.json", content: `{"format":"nago-backup","version":3}`}), backup.ErrNewerFormat},
		{"parent", zipOf(t, entry{name: "nago-backup.json", content: manifest}, entry{name: "data/../evil", content: "x"}), backup.ErrNoBackup},
		{"absolute", zipOf(t, entry{name: "nago-backup.json", content: manifest}, entry{name: "data//etc/evil", content: "x"}), backup.ErrNoBackup},
		{"outside data", zipOf(t, entry{name: "nago-backup.json", content: manifest}, entry{name: "evil", content: "x"}), backup.ErrNoBackup},
		{"backslash", zipOf(t, entry{name: "nago-backup.json", content: manifest}, entry{name: `data/..\evil`, content: "x"}), backup.ErrNoBackup},
		{"symlink", zipOf(t, entry{name: "nago-backup.json", content: manifest}, entry{name: "data/link", content: "/etc/passwd", mode: os.ModeSymlink | 0777}), backup.ErrNoBackup},
		{"too many files", zipOf(t, entry{name: "nago-backup.json", content: `{"format":"nago-backup","version":2,"files":1,"bytes":1}`}, entry{name: "data/a", content: "a"}, entry{name: "data/b", content: "b"}), backup.ErrNoBackup},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			dst := openApp(t, dir, "app")
			_, err := dst.uc.Restore(context.Background(), user.SU(), bytes.NewReader(c.zipped))
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("expected %v, got %v", c.wantErr, err)
			}

			if exists(filepath.Join(dir, "restore", "staging")) || exists(filepath.Join(dir, "restore", "staged.json")) {
				t.Fatal("unpacked files left")
			}

			if exists(filepath.Join(filepath.Dir(dir), "evil")) || exists(filepath.Join(dir, "restore", "evil")) {
				t.Fatal("wrote outside")
			}
		})
	}
}

// TestRestoreLeavesOutLocalEntries: local entries of a backup, e.g. a master key, a command of adm or a state of a
// restore, are not unpacked.
func TestRestoreLeavesOutLocalEntries(t *testing.T) {
	dir := t.TempDir()
	dst := openApp(t, dir, "app")
	zipped := zipOf(t,
		entry{name: "nago-backup.json", content: manifest},
		entry{name: "data/.masterkey", content: "evil key"},
		entry{name: "data/adm/once-after-cfg/cmd.json", content: "{}"},
		entry{name: "data/restore/state", content: "staged"},
		entry{name: "data/log/a.txt", content: "a"},
	)

	staged, err := dst.uc.Restore(context.Background(), user.SU(), bytes.NewReader(zipped))
	if err != nil {
		t.Fatal(err)
	}

	if staged.Manifest.Files != 10 {
		t.Fatalf("manifest: %+v", staged.Manifest)
	}

	var files []string
	_ = filepath.WalkDir(filepath.Join(dir, "restore", "staging"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(filepath.Join(dir, "restore", "staging"), p)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})

	if !slices.Equal(files, []string{"log/a.txt"}) {
		t.Fatalf("unpacked: %q", files)
	}

	if exists(filepath.Join(dir, "restore", "state")) {
		t.Fatal("a state of the backup became the state of the restore")
	}
}

// TestRestoreRejectsDuplicates: a zip, which contains a name twice, fails.
func TestRestoreRejectsDuplicates(t *testing.T) {
	dst := openApp(t, t.TempDir(), "app")
	zipped := zipOf(t,
		entry{name: "nago-backup.json", content: manifest},
		entry{name: "data/a", content: "1"},
		entry{name: "data/a", content: "2"},
	)

	if _, err := dst.uc.Restore(context.Background(), user.SU(), bytes.NewReader(zipped)); err == nil {
		t.Fatal("expected an error")
	}
}
