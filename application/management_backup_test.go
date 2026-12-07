// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.wdy.de/nago/application/backup"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// staticSource returns a source of dir, which contributes the files of files with their contents.
func staticSource(dir string, files map[string]string) backup.Source {
	return backup.Source{
		Dir: dir,
		Copy: func(ctx context.Context, add backup.AddFunc) error {
			for name, content := range files {
				if err := add(name, int64(len(content)), strings.NewReader(content)); err != nil {
					return err
				}
			}

			return nil
		},
	}
}

func newBackupTestConfigurator(t *testing.T) *Configurator {
	t.Helper()
	c := &Configurator{
		dataDir:       t.TempDir(),
		applicationID: "de.worldiety.backupsourcetest",
		factories:     map[proto.RootViewID]func(wnd core.Window) core.View{},
	}

	t.Cleanup(func() {
		if c.stores != nil {
			_ = c.stores.Close()
		}
	})

	return c
}

// backupEntries writes a backup of c and returns the contents of its files below data/ by their names.
func backupEntries(t *testing.T, c *Configurator) (map[string]string, error) {
	t.Helper()
	bm, err := c.BackupManagement()
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := bm.UseCases.Backup(context.Background(), user.SU(), &buf); err != nil {
		return nil, err
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}

	entries := map[string]string{}
	for _, f := range zr.File {
		name, ok := strings.CutPrefix(f.Name, "data/")
		if !ok {
			continue
		}

		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}

		content, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}

		entries[name] = string(content)
	}

	return entries, nil
}

func writeDataFile(t *testing.T, c *Configurator, rel, content string) {
	t.Helper()
	p := filepath.Join(c.DataDir(), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

// An added source contributes every file of its directory: the backup has the files of the source and none of the
// directory as it is, while a file beside the directory is copied as it is.
func TestAddBackupSourceContributesItsDirectory(t *testing.T) {
	c := newBackupTestConfigurator(t)
	writeDataFile(t, c, "app-db/raw.sqlite", "raw")
	writeDataFile(t, c, "app-db/sub/raw.txt", "raw")
	writeDataFile(t, c, "app-dbx/beside.txt", "beside")

	if err := c.AddBackupSource(staticSource("app-db", map[string]string{"copy.sqlite": "consistent", "sub/copy.txt": "sub"})); err != nil {
		t.Fatal(err)
	}

	entries, err := backupEntries(t, c)
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{"app-db/copy.sqlite": "consistent", "app-db/sub/copy.txt": "sub", "app-dbx/beside.txt": "beside"} {
		if got, ok := entries[name]; !ok || got != want {
			t.Errorf("entry %s = %q, %v; want %q", name, got, ok, want)
		}
	}

	for _, name := range []string{"app-db/raw.sqlite", "app-db/sub/raw.txt"} {
		if _, ok := entries[name]; ok {
			t.Errorf("entry %s copied as it is, although a source contributes its directory", name)
		}
	}
}

// AddBackupSource rejects an empty directory, one which is not within the data directory, a local entry and one
// which overlaps with a source added before; each row beside the one, which it accepts.
func TestAddBackupSourceRejects(t *testing.T) {
	rows := []struct {
		dir string
		ok  bool
	}{
		{"", false},
		{"..", false},
		{"../outside", false},
		{"/abs", false},
		{"a/../b", false},
		{"a/", false},
		{"./a", false},
		{".", false}, // the whole data directory
		{`a\b`, false},
		{"tmp", false},
		{"adm/x", false},
		{"restore", false},
		{".masterkey", false},
		{"db", false},        // the same as the source added before
		{"db/areas", false},  // within it
		{"x", false},         // contains x/y
		{"dbx", true},        // a prefix, but not segment by segment
		{"x/yz", true},       // beside x/y
		{"other/db", true},   // the same name elsewhere
		{"tmpdir", true},     // not the local entry tmp
		{"y/x", true},        // not x
		{"other", false},     // contains other/db added in a row before
		{"other/dbz", true},  // beside other/db
		{"nested/a/b", true}, // deep
		{"nested/a", false},  // contains it
	}

	c := newBackupTestConfigurator(t)
	for _, dir := range []string{"db", "x/y"} {
		if err := c.AddBackupSource(staticSource(dir, nil)); err != nil {
			t.Fatalf("setup %s: %v", dir, err)
		}
	}

	for _, r := range rows {
		err := c.AddBackupSource(staticSource(r.dir, nil))
		if (err == nil) != r.ok {
			t.Errorf("AddBackupSource(%q) = %v; want ok %v", r.dir, err, r.ok)
		}
	}

	if err := c.AddBackupSource(backup.Source{Dir: "nocopy"}); err == nil {
		t.Error("AddBackupSource without Copy accepted")
	}

	// the accepted ones do not overlap, thus a backup with them succeeds
	if _, err := backupEntries(t, c); err != nil {
		t.Fatal(err)
	}
}

// A source of the application, which overlaps with a source of Nago, lets the backup fail; the same source beside it
// lets it succeed.
func TestAddBackupSourceOverlapsWithNago(t *testing.T) {
	rows := []struct {
		dir string
		ok  bool
	}{
		{"tdb", false},
		{"tdb/inner", false},
		{"files", false},
		{"audit.ndb", false},
		{"audit.ndb/x", false},
		{"tdbx", true},
		{"filesx/inner", true},
		{"audit.ndbx", true},
	}

	for _, r := range rows {
		t.Run(r.dir, func(t *testing.T) {
			c := newBackupTestConfigurator(t)
			if _, err := c.OpenNDB("audit.ndb"); err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				for _, inst := range c.NDBInstances() {
					_ = inst.DB.Close()
				}
			})

			// accepted while configuring, before the stores exist
			if err := c.AddBackupSource(staticSource(r.dir, map[string]string{"f": "v"})); err != nil {
				t.Fatal(err)
			}

			entries, err := backupEntries(t, c)
			if (err == nil) != r.ok {
				t.Fatalf("backup with the source %q: %v; want ok %v", r.dir, err, r.ok)
			}

			if r.ok && entries[r.dir+"/f"] != "v" {
				t.Errorf("backup has no file of the source %q: %v", r.dir, entries)
			}
		})
	}
}
