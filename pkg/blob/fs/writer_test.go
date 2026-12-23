// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package fs

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"go.wdy.de/nago/pkg/blob"
)

func tmpFiles(t *testing.T, dir string) []string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if err != nil {
		t.Fatal(err)
	}

	return files
}

// An interrupted upload must neither create the blob nor occupy the disk.
func TestInterruptedWriteLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	store, err := NewBlobStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	interrupted := errors.New("interrupted")
	src := io.MultiReader(strings.NewReader("hello"), iotest.ErrReader(interrupted))
	if _, err := blob.Write(store, "a", src); !errors.Is(err, interrupted) {
		t.Fatalf("unexpected error: %v", err)
	}

	if ok, err := store.Exists(context.Background(), "a"); ok || err != nil {
		t.Fatalf("the blob must not exist: %v %v", ok, err)
	}

	if files := tmpFiles(t, dir); len(files) != 0 {
		t.Fatalf("unexpected files: %v", files)
	}

	if _, err := blob.Write(store, "a", strings.NewReader("hello")); err != nil {
		t.Fatal(err)
	}

	if files := tmpFiles(t, dir); len(files) != 0 {
		t.Fatalf("unexpected files: %v", files)
	}
}

// A process may end while it writes.
func TestOpenRemovesStaleTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, strings.Repeat("0f", 16)+".tmp")
	foreign := filepath.Join(dir, "notes.tmp")
	for _, name := range []string{stale, foreign} {
		if err := os.WriteFile(name, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	store, err := NewBlobStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if files := tmpFiles(t, dir); len(files) != 1 || files[0] != foreign {
		t.Fatalf("unexpected files: %v", files)
	}
}

// A deletion holds the lock, while it removes the file of content, which nobody refers to anymore. If a writer put the
// same content there in the meantime, its new blob would have no file.
func TestWriterWaitsForADeletion(t *testing.T) {
	dir := t.TempDir()
	store, err := NewBlobStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	store.dirLock.Lock()
	written := make(chan error, 1)
	go func() {
		_, err := blob.Write(store, "a", strings.NewReader("hello"))
		written <- err
	}()

	hash := sha512.Sum512_256([]byte("hello"))
	target := store.filepath(hex.EncodeToString(hash[:]))
	for range 20 {
		time.Sleep(2 * time.Millisecond)
		if _, err := os.Stat(target); err == nil {
			t.Error("the content must not appear, while the lock is held")
			break
		}
	}

	store.dirLock.Unlock()
	if err := <-written; err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
}
