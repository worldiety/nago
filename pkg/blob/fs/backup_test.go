// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package fs

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"go.wdy.de/nago/pkg/blob"
)

func put(t *testing.T, b *BlobStore, key, value string) {
	t.Helper()
	if err := blob.Put(b, key, []byte(value)); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, b *BlobStore, key string) (string, bool) {
	t.Helper()
	opt, err := blob.Get(b, key)
	if err != nil {
		t.Fatal(err)
	}

	if opt.IsNone() {
		return "", false
	}

	return string(opt.Unwrap()), true
}

// TestBlobStore_Backup: a deletion while a backup runs keeps the data file until the backup has ended, thus the
// copy of the store has every file of its index. Afterwards, the data file is removed, unless it is referred to again.
func TestBlobStore_Backup(t *testing.T) {
	b, err := NewBlobStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	defer b.Close()

	put(t, b, "a", "content of a")
	put(t, b, "b", "content of b")
	put(t, b, "c", "content of c")
	put(t, b, "shared", "content of c")

	dst := t.TempDir()
	first := true
	err = b.Backup(context.Background(), func(name string, size int64, r io.Reader) error {
		if filepath.Base(name) == "tdb.lock" || filepath.Ext(name) == ".tmp" {
			t.Errorf("copied %s", name)
		}

		target := filepath.Join(dst, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}

		f, err := os.Create(target)
		if err != nil {
			return err
		}

		defer f.Close()
		if _, err := io.Copy(f, r); err != nil {
			return err
		}

		if first {
			first = false
			// after the moment of the image, before its data files
			if err := b.Delete(context.Background(), "a"); err != nil {
				return err
			}

			if err := b.Delete(context.Background(), "b"); err != nil {
				return err
			}

			// refers to the data of b again
			put(t, b, "b2", "content of b")
			put(t, b, "d", "content of d")
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}

	if _, ok := get(t, b, "a"); ok {
		t.Fatal("a still exists")
	}

	// the data file of a is gone, that of b is kept for b2
	var files int
	_ = filepath.WalkDir(b.baseDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(filepath.Dir(p)) != idxDir {
			files++
		}
		return nil
	})

	if files != 3 {
		t.Fatalf("data files of the store: %d, want those of b, c and d", files)
	}

	if v, ok := get(t, b, "b2"); !ok || v != "content of b" {
		t.Fatalf("b2: %q %v", v, ok)
	}

	restored, err := NewBlobStore(dst)
	if err != nil {
		t.Fatal(err)
	}

	defer restored.Close()

	for key, want := range map[string]string{"a": "content of a", "b": "content of b", "c": "content of c", "shared": "content of c"} {
		if v, ok := get(t, restored, key); !ok || v != want {
			t.Fatalf("restored %s: %q %v", key, v, ok)
		}
	}

	for _, key := range []string{"b2", "d"} {
		if _, ok := get(t, restored, key); ok {
			t.Fatalf("restored %s, which has been written after the moment of the backup", key)
		}
	}
}
