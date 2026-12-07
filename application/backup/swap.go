// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"go.wdy.de/nago/pkg/data"
)

// ApplyPending completes a restore, which [ApplyRestore] has confirmed: it moves the data of dataDir into a directory
// aside and the unpacked backup into its place, except the local entries, see [Settings.Local], which stay. It must
// run, before anything opens a file of dataDir. A crash in between leaves a state, which the next call completes. The
// former data stays aside, until [Finish] removes it. ApplyPending tells, whether it has completed a restore.
func ApplyPending(dataDir string, local []string) (bool, error) {
	restore := filepath.Join(dataDir, restoreDir)
	state, err := os.ReadFile(filepath.Join(restore, stateName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}

		return false, err
	}

	previous := filepath.Join(restore, previousDir)
	staging := filepath.Join(restore, stagingDir)

	switch string(state) {
	case stateStaged:
		slog.Warn("restore", "action", "moving the data aside", "dir", previous)
		if err := os.MkdirAll(previous, 0700); err != nil {
			return false, err
		}

		if err := moveEntries(dataDir, previous, local); err != nil {
			return false, fmt.Errorf("cannot move the data aside: %w", err)
		}

		if err := writeFileAtomic(filepath.Join(restore, stateName), []byte(stateCleared)); err != nil {
			return false, err
		}

		fallthrough
	case stateCleared:
		slog.Warn("restore", "action", "moving the backup into place", "dir", staging)
		if err := moveEntries(staging, dataDir, local); err != nil {
			return false, fmt.Errorf("cannot move the backup into place: %w", err)
		}

		if err := os.Remove(filepath.Join(restore, stagedName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}

		if err := os.RemoveAll(staging); err != nil {
			return false, err
		}

		if err := writeFileAtomic(filepath.Join(restore, stateName), []byte(stateSwapped)); err != nil {
			return false, err
		}

		slog.Warn("restore", "action", "data restored, the former data waits for a successful start", "dir", previous)
		return true, nil
	case stateSwapped:
		// the former start has not finished
		return false, nil
	default:
		return false, fmt.Errorf("unknown state of the restore in %s: %q", restore, state)
	}
}

// moveEntries renames the entries of src into dst, except the local ones. A name, which exists in dst, fails.
func moveEntries(src, dst string, local []string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return err
	}

	for _, e := range entries {
		if isLocal(local, e.Name()) {
			continue
		}

		target := filepath.Join(dst, e.Name())
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("%s exists already", target)
		}

		if err := os.Rename(filepath.Join(src, e.Name()), target); err != nil {
			return err
		}
	}

	syncDir(src)
	syncDir(dst)
	return nil
}

// Finish ends a restore, after the application has started with the restored data, and cleans up the directory of
// the restores: it removes the former data, an unpacked backup, which has not been confirmed, and copies of uploads.
// It renames them at once and removes them in the background, which may take a while for many files. Call it once at
// the start, after [ApplyPending] and before a [Restore] may run.
func Finish(dataDir string) {
	restore := filepath.Join(dataDir, restoreDir)
	state, err := os.ReadFile(filepath.Join(restore, stateName))
	switch {
	case err == nil && string(state) != stateSwapped:
		// ApplyPending has not run on this directory
		slog.Error("restore", "action", "cannot finish a restore, which has not been applied", "state", string(state))
		return
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		slog.Error("restore", "action", "cannot read the state of the restore", "err", err)
		return
	}

	entries, err := os.ReadDir(restore)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Error("restore", "action", "cannot read the directory of the restores", "err", err)
		}

		return
	}

	var trash []string
	for _, e := range entries {
		name := e.Name()
		switch {
		case strings.HasPrefix(name, trashPrefix):
			trash = append(trash, filepath.Join(restore, name))
		case name == previousDir, name == stagingDir, name == stagedName, strings.HasPrefix(name, uploadPrefix),
			strings.HasSuffix(name, ".tmp"):
			dst := filepath.Join(restore, trashPrefix+data.RandIdent[string]())
			if err := os.Rename(filepath.Join(restore, name), dst); err != nil {
				slog.Error("restore", "action", "cannot move aside", "name", name, "err", err)
				continue
			}

			trash = append(trash, dst)
		}
	}

	if err := os.Remove(filepath.Join(restore, stateName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Error("restore", "action", "cannot remove the state of the restore", "err", err)
	} else if err == nil {
		slog.Info("restore", "action", "complete, the former data is removed in the background")
	}

	if len(trash) == 0 {
		return
	}

	go func() {
		for _, dir := range trash {
			if err := os.RemoveAll(dir); err != nil {
				slog.Error("restore", "action", "cannot remove", "dir", dir, "err", err)
			}
		}
	}()
}
