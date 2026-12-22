// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package tdb

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// backupInto writes the files of a backup of db into dir; between calls the files of the first add.
func backupInto(t *testing.T, db *DB, dir string, between func()) {
	t.Helper()

	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}

	var names []string
	err := db.Backup(func(name string, size int64, r io.Reader) error {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}

		defer f.Close()

		n, err := io.Copy(f, r)
		if err != nil {
			return err
		}

		if n != size {
			return fmt.Errorf("%s: copied %d of %d bytes", name, n, size)
		}

		if len(names) == 0 && between != nil {
			between()
		}

		names = append(names, name)
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}

	if len(names) != 2 || names[0] != snapName || names[1] != logName {
		t.Fatalf("files of the backup: %v", names)
	}
}

func readValue(t *testing.T, db *DB, bucket, key string) (string, bool) {
	t.Helper()

	opt := db.Get(bucket, key)
	if opt.IsNone() {
		return "", false
	}

	r := opt.Unwrap()
	defer r.Close()

	buf, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}

	return string(buf), true
}

// TestDB_BackupCompactionBetweenFiles: a compaction, which replaces both files after the compacted file has been
// copied and before the log, does not change the backup, which holds the entries of its start.
func TestDB_BackupCompactionBetweenFiles(t *testing.T) {
	for _, logOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("logOnly=%v", logOnly), func(t *testing.T) {
			db, err := OpenWithOptions(t.TempDir(), Options{GCPercent: -1})
			if err != nil {
				t.Fatal(err)
			}

			defer closeDB(&db)

			for i := range 100 {
				if err := db.Set("b", "k"+strconv.Itoa(i), []byte("v"+strconv.Itoa(i))); err != nil {
					t.Fatal(err)
				}
			}

			// some entries in the compacted file, the others in the log
			if err := db.Compact(); err != nil {
				t.Fatal(err)
			}

			for i := 100; i < 200; i++ {
				if err := db.Set("b", "k"+strconv.Itoa(i), []byte("v"+strconv.Itoa(i))); err != nil {
					t.Fatal(err)
				}
			}

			dst := filepath.Join(t.TempDir(), "copy")
			backupInto(t, db, dst, func() {
				for i := range 300 {
					if err := db.Set("b", "k"+strconv.Itoa(i), []byte("changed")); err != nil {
						t.Fatal(err)
					}
				}

				for i := 0; i < 300; i += 3 {
					if err := db.Delete("b", "k"+strconv.Itoa(i)); err != nil {
						t.Fatal(err)
					}
				}

				if err := db.compact(logOnly); err != nil {
					t.Fatal(err)
				}
			})

			restored, err := Open(dst)
			if err != nil {
				t.Fatal(err)
			}

			defer closeDB(&restored)

			if n := restored.Len("b"); n != 200 {
				t.Fatalf("entries: %d", n)
			}

			for i := range 200 {
				v, ok := readValue(t, restored, "b", "k"+strconv.Itoa(i))
				if !ok || v != "v"+strconv.Itoa(i) {
					t.Fatalf("k%d: %q %v", i, v, ok)
				}
			}
		})
	}
}

// TestDB_BackupConcurrentWrites must be run with the race detector: a backup amid writes and automatic compactions
// equals a crash at some moment, i.e. the counter tells which entries exist.
func TestDB_BackupConcurrentWrites(t *testing.T) {
	db, err := OpenWithOptions(t.TempDir(), Options{GCPercent: 10, MinGarbage: 1024})
	if err != nil {
		t.Fatal(err)
	}

	defer closeDB(&db)

	var written atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}

			if err := db.Set("b", "k"+strconv.Itoa(i), []byte("v"+strconv.Itoa(i))); err != nil {
				t.Error(err)
				return
			}

			// overwrites leave garbage behind, which starts compactions
			if err := db.Set("c", "counter", []byte(strconv.Itoa(i))); err != nil {
				t.Error(err)
				return
			}

			written.Store(int64(i))
		}
	})

	// the compactions run in the background, thus the amount of written entries alone does not tell that one has ended
	deadline := time.Now().Add(30 * time.Second)
	for written.Load() < 2000 || db.Stats().Compactions == 0 && db.Stats().LogCompactions == 0 {
		if t.Failed() || time.Now().After(deadline) {
			close(stop)
			wg.Wait()
			t.Fatal("expected compactions while writing")
		}

		time.Sleep(time.Millisecond)
	}

	dst := filepath.Join(t.TempDir(), "copy")
	backupInto(t, db, dst, nil)
	close(stop)
	wg.Wait()

	restored, err := Open(dst)
	if err != nil {
		t.Fatal(err)
	}

	defer closeDB(&restored)

	v, ok := readValue(t, restored, "c", "counter")
	if !ok {
		t.Fatal("counter is missing")
	}

	counter, err := strconv.Atoi(v)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i <= counter; i++ {
		if v, ok := readValue(t, restored, "b", "k"+strconv.Itoa(i)); !ok || v != "v"+strconv.Itoa(i) {
			t.Fatalf("k%d of counter %d: %q %v", i, counter, v, ok)
		}
	}

	// the entry, which follows the counter, may exist, nothing behind it
	if n := restored.Len("b"); n != counter+1 && n != counter+2 {
		t.Fatalf("entries %d, counter %d", n, counter)
	}
}

// TestDB_BackupClosed fails for a closed database.
func TestDB_BackupClosed(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	err = db.Backup(func(name string, size int64, r io.Reader) error { return nil })
	if err != ErrClosed {
		t.Fatalf("expected ErrClosed, got %v", err)
	}
}
