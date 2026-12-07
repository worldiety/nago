// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package backup

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func put(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	var res []string
	for _, e := range entries {
		res = append(res, e.Name())
	}

	return res
}

// prepared returns a data directory with the entries old1, old2, the local .masterkey and a confirmed restore of new1,
// new2.
func prepared(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	put(t, filepath.Join(dir, "old1", "f"), "old")
	put(t, filepath.Join(dir, "old2"), "old")
	put(t, filepath.Join(dir, ".masterkey"), "key")
	put(t, filepath.Join(dir, restoreDir, stagingDir, "new1", "f"), "new")
	put(t, filepath.Join(dir, restoreDir, stagingDir, "new2"), "new")
	put(t, filepath.Join(dir, restoreDir, stagedName), "{}")
	put(t, filepath.Join(dir, restoreDir, stateName), stateStaged)
	return dir
}

func checkSwapped(t *testing.T, dir string) {
	t.Helper()
	if got := names(t, dir); !slices.Equal(got, []string{".masterkey", "new1", "new2", restoreDir}) {
		t.Fatalf("data directory: %q", got)
	}

	if got := names(t, filepath.Join(dir, restoreDir, previousDir)); !slices.Equal(got, []string{"old1", "old2"}) {
		t.Fatalf("former data: %q", got)
	}

	if got := names(t, filepath.Join(dir, restoreDir)); !slices.Equal(got, []string{previousDir, stateName}) {
		t.Fatalf("restore directory: %q", got)
	}

	state, err := os.ReadFile(filepath.Join(dir, restoreDir, stateName))
	if err != nil || string(state) != stateSwapped {
		t.Fatalf("state %q %v", state, err)
	}
}

// TestApplyPending_ResumesAfterCrash: a crash at any point of the swap leaves a state, which the next start
// completes.
func TestApplyPending_ResumesAfterCrash(t *testing.T) {
	local := []string{".masterkey"}

	t.Run("complete", func(t *testing.T) {
		dir := prepared(t)
		applied, err := ApplyPending(dir, local)
		if err != nil || !applied {
			t.Fatalf("%v %v", applied, err)
		}

		checkSwapped(t, dir)
	})

	t.Run("crash while moving the data aside", func(t *testing.T) {
		dir := prepared(t)
		if err := os.MkdirAll(filepath.Join(dir, restoreDir, previousDir), 0700); err != nil {
			t.Fatal(err)
		}

		if err := os.Rename(filepath.Join(dir, "old1"), filepath.Join(dir, restoreDir, previousDir, "old1")); err != nil {
			t.Fatal(err)
		}

		if _, err := ApplyPending(dir, local); err != nil {
			t.Fatal(err)
		}

		checkSwapped(t, dir)
	})

	t.Run("crash while moving the backup into place", func(t *testing.T) {
		dir := prepared(t)
		if err := os.MkdirAll(filepath.Join(dir, restoreDir, previousDir), 0700); err != nil {
			t.Fatal(err)
		}

		for _, name := range []string{"old1", "old2"} {
			if err := os.Rename(filepath.Join(dir, name), filepath.Join(dir, restoreDir, previousDir, name)); err != nil {
				t.Fatal(err)
			}
		}

		if err := os.Rename(filepath.Join(dir, restoreDir, stagingDir, "new1"), filepath.Join(dir, "new1")); err != nil {
			t.Fatal(err)
		}

		put(t, filepath.Join(dir, restoreDir, stateName), stateCleared)
		if _, err := ApplyPending(dir, local); err != nil {
			t.Fatal(err)
		}

		checkSwapped(t, dir)
	})

	t.Run("crash before the start has finished", func(t *testing.T) {
		dir := prepared(t)
		if _, err := ApplyPending(dir, local); err != nil {
			t.Fatal(err)
		}

		// the restored data has been used meanwhile
		put(t, filepath.Join(dir, "new3"), "written after the restore")
		applied, err := ApplyPending(dir, local)
		if err != nil || applied {
			t.Fatalf("%v %v", applied, err)
		}

		if got := names(t, dir); !slices.Equal(got, []string{".masterkey", "new1", "new2", "new3", restoreDir}) {
			t.Fatalf("data directory: %q", got)
		}
	})

	t.Run("unknown state", func(t *testing.T) {
		dir := prepared(t)
		put(t, filepath.Join(dir, restoreDir, stateName), "garbage")
		if _, err := ApplyPending(dir, local); err == nil {
			t.Fatal("expected an error")
		}

		if got := names(t, dir); !slices.Contains(got, "old1") {
			t.Fatalf("data directory changed: %q", got)
		}
	})
}

// TestFinish_KeepsAnUnfinishedRestore: Finish does not remove the former data of a restore, which ApplyPending has
// not completed, and removes an unconfirmed unpacked backup.
func TestFinish_KeepsAnUnfinishedRestore(t *testing.T) {
	dir := prepared(t)
	Finish(dir)
	if !slices.Contains(names(t, dir), "old1") || !slices.Contains(names(t, filepath.Join(dir, restoreDir)), stagingDir) {
		t.Fatal("Finish touched a restore, which has not been applied")
	}

	dir = t.TempDir()
	put(t, filepath.Join(dir, restoreDir, stagingDir, "new1"), "new")
	put(t, filepath.Join(dir, restoreDir, stagedName), "{}")
	Finish(dir)
	for _, name := range names(t, filepath.Join(dir, restoreDir)) {
		if name == stagingDir || name == stagedName {
			t.Fatalf("unconfirmed backup left: %s", name)
		}
	}
}
