// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/worldiety/option"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/xstrings"
	"golang.org/x/text/language"
)

var (
	// ErrFormerFormat rejects a backup of the former format, which had an index.json instead of a manifest.
	ErrFormerFormat = std.NewLocalizedError("Veraltetes Backup", "Das Backup hat das frühere Format, das nicht mehr eingespielt werden kann. Erstellen Sie ein neues Backup mit der aktuellen Version.")
	// ErrNoBackup rejects a zip file without a manifest.
	ErrNoBackup = std.NewLocalizedError("Kein Backup", "Die Datei ist kein Backup dieser Anwendung.")
	// ErrNewerFormat rejects a backup of a newer version of the format.
	ErrNewerFormat = std.NewLocalizedError("Neueres Backup", "Das Backup stammt von einer neueren Version und kann mit dieser Version nicht eingespielt werden.")
	// ErrRestorePending rejects a restore, while a confirmed one waits for the next start.
	ErrRestorePending = std.NewLocalizedError("Wiederherstellung läuft", "Eine Wiederherstellung ist bestätigt und wird beim nächsten Start ausgeführt.")
	// ErrNothingStaged rejects to apply a restore without an unpacked backup.
	ErrNothingStaged = std.NewLocalizedError("Kein Backup", "Es ist kein Backup für die Wiederherstellung vorbereitet.")
)

// restorer implements the use cases of a restore, which are mutually exclusive within the process.
type restorer struct {
	settings Settings
	mutex    sync.Mutex
}

func (r *restorer) dir(elem ...string) string {
	return filepath.Join(append([]string{r.settings.DataDir, restoreDir}, elem...)...)
}

func (r *restorer) restore(ctx context.Context, subject auth.Subject, src io.Reader) (Staged, error) {
	if err := subject.Audit(PermRestore); err != nil {
		return Staged{}, err
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()

	slog.Info("restore", "action", "unpacking started", "userID", subject.ID(), "userEMail", subject.Email())

	if err := r.checkNotPending(); err != nil {
		return Staged{}, err
	}

	if err := r.removeStaged(); err != nil {
		return Staged{}, err
	}

	if err := os.MkdirAll(r.dir(), 0700); err != nil {
		return Staged{}, err
	}

	ra, size, cleanup, err := r.readerAt(src)
	if err != nil {
		return Staged{}, err
	}

	defer cleanup()

	staged, err := r.unpack(ctx, ra, size)
	if err != nil {
		if rerr := r.removeStaged(); rerr != nil {
			slog.Error("restore", "action", "cannot remove the unpacked files", "err", rerr)
		}

		slog.Error("restore", "action", "unpacking failed", "err", err)
		return Staged{}, err
	}

	slog.Info("restore", "action", "unpacking complete", "application", staged.Manifest.Application, "createdAt", staged.Manifest.CreatedAt, "files", staged.Manifest.Files, "bytes", staged.Manifest.Bytes)
	return staged, nil
}

// readerAt returns src for random access, if it allows it, e.g. an uploaded file, or a copy in the directory of the
// restores, which cleanup removes.
func (r *restorer) readerAt(src io.Reader) (io.ReaderAt, int64, func(), error) {
	if ra, ok := src.(interface {
		io.ReaderAt
		io.Seeker
	}); ok {
		size, err := ra.Seek(0, io.SeekEnd)
		if err == nil {
			return ra, size, func() {}, nil
		}
	}

	f, err := os.CreateTemp(r.dir(), uploadPrefix+"*.zip")
	if err != nil {
		return nil, 0, nil, err
	}

	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}

	size, err := io.Copy(f, src)
	if err != nil {
		cleanup()
		return nil, 0, nil, fmt.Errorf("cannot receive the backup: %w", err)
	}

	return f, size, cleanup, nil
}

// unpack checks the backup and writes its files into the staging directory. Reading a file of a zip to its end
// checks its CRC-32.
func (r *restorer) unpack(ctx context.Context, ra io.ReaderAt, size int64) (Staged, error) {
	zr, err := zip.NewReader(ra, size)
	if err != nil {
		return Staged{}, fmt.Errorf("%w: %w", ErrNoBackup, err)
	}

	manifest, err := readManifest(zr)
	if err != nil {
		return Staged{}, err
	}

	// check every name, before anything is written
	var need uint64
	for _, f := range zr.File {
		if f.Name == manifestName {
			continue
		}

		rel, ok := strings.CutPrefix(f.Name, dataPrefix)
		rel = strings.TrimSuffix(rel, "/")
		if !ok || !validName(rel) {
			return Staged{}, fmt.Errorf("%w: invalid entry %q", ErrNoBackup, f.Name)
		}

		if !f.Mode().IsRegular() && !f.Mode().IsDir() {
			return Staged{}, fmt.Errorf("%w: entry %q is no regular file", ErrNoBackup, f.Name)
		}

		need += f.UncompressedSize64
	}

	staging := r.dir(stagingDir)
	if err := os.MkdirAll(staging, 0700); err != nil {
		return Staged{}, err
	}

	if free, ok := freeSpace(staging); ok && need > free {
		return Staged{}, std.NewLocalizedError("Zu wenig Speicherplatz", fmt.Sprintf("Das entpackte Backup braucht %s, frei sind %s.", xstrings.FormatByteSize(language.German, int64(need), 1), xstrings.FormatByteSize(language.German, int64(free), 1)))
	}

	var files, bytes int64
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return Staged{}, err
		}

		if f.Name == manifestName || f.Mode().IsDir() {
			continue
		}

		rel := strings.TrimPrefix(f.Name, dataPrefix)
		if isLocal(r.settings.Local, rel) {
			slog.Warn("restore", "action", "local file of the backup left out", "file", rel)
			continue
		}

		n, err := unpackFile(f, filepath.Join(staging, filepath.FromSlash(rel)))
		if err != nil {
			return Staged{}, fmt.Errorf("cannot unpack %s: %w", rel, err)
		}

		files++
		bytes += n
	}

	if files > manifest.Files || bytes > manifest.Bytes {
		return Staged{}, fmt.Errorf("%w: it has more files than its manifest", ErrNoBackup)
	}

	staged := Staged{
		Manifest:         manifest,
		OtherApplication: manifest.Application != r.settings.Application,
	}

	buf, err := json.Marshal(staged)
	if err != nil {
		return Staged{}, err
	}

	if err := writeFileAtomic(r.dir(stagedName), buf); err != nil {
		return Staged{}, err
	}

	return staged, nil
}

func readManifest(zr *zip.Reader) (Manifest, error) {
	var manifest Manifest
	mf, err := zr.Open(manifestName)
	if err != nil {
		if _, ferr := zr.Open(formerIndexName); ferr == nil {
			return manifest, ErrFormerFormat
		}

		return manifest, ErrNoBackup
	}

	defer mf.Close()

	if err := json.NewDecoder(io.LimitReader(mf, 1024*1024)).Decode(&manifest); err != nil {
		return manifest, fmt.Errorf("%w: %w", ErrNoBackup, err)
	}

	if manifest.Format != manifestFormat {
		return manifest, ErrNoBackup
	}

	if manifest.Version > manifestVersion {
		return manifest, ErrNewerFormat
	}

	return manifest, nil
}

func unpackFile(f *zip.File, dst string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return 0, err
	}

	rc, err := f.Open()
	if err != nil {
		return 0, err
	}

	defer rc.Close()

	// O_EXCL rejects a name, which the zip contains twice
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, err
	}

	n, err := io.Copy(out, rc)
	if cerr := out.Close(); err == nil {
		err = cerr
	}

	return n, err
}

func (r *restorer) findStaged(subject auth.Subject) (option.Opt[Staged], error) {
	if err := subject.Audit(PermRestore); err != nil {
		return option.None[Staged](), err
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()

	return r.staged()
}

func (r *restorer) staged() (option.Opt[Staged], error) {
	buf, err := os.ReadFile(r.dir(stagedName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return option.None[Staged](), nil
		}

		return option.None[Staged](), err
	}

	var staged Staged
	if err := json.Unmarshal(buf, &staged); err != nil {
		return option.None[Staged](), err
	}

	return option.Some(staged), nil
}

func (r *restorer) apply(subject auth.Subject) error {
	if err := subject.Audit(PermRestore); err != nil {
		return err
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()

	if err := r.checkNotPending(); err != nil {
		return err
	}

	optStaged, err := r.staged()
	if err != nil {
		return err
	}

	if optStaged.IsNone() {
		return ErrNothingStaged
	}

	// the unpacked files must be on disk, before the state lets the start replace the data by them
	syncFilesystems()

	if err := writeFileAtomic(r.dir(stateName), []byte(stateStaged)); err != nil {
		return err
	}

	staged := optStaged.Unwrap()
	slog.Warn("restore", "action", "confirmed, restarting", "userID", subject.ID(), "userEMail", subject.Email(), "application", staged.Manifest.Application, "createdAt", staged.Manifest.CreatedAt)

	if r.settings.Restart != nil {
		r.settings.Restart()
	} else {
		slog.Warn("restore", "action", "restart the application to complete the restore")
	}

	return nil
}

func (r *restorer) discard(subject auth.Subject) error {
	if err := subject.Audit(PermRestore); err != nil {
		return err
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()

	if err := r.checkNotPending(); err != nil {
		return err
	}

	slog.Info("restore", "action", "discarded", "userID", subject.ID(), "userEMail", subject.Email())
	return r.removeStaged()
}

func (r *restorer) checkNotPending() error {
	if _, err := os.Stat(r.dir(stateName)); err == nil {
		return ErrRestorePending
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

// removeStaged removes an unpacked backup: first the mark of its completion, then its files.
func (r *restorer) removeStaged() error {
	if err := os.Remove(r.dir(stagedName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return os.RemoveAll(r.dir(stagingDir))
}

// writeFileAtomic writes the file by renaming a temporary one, which it has synced, and syncs the directory.
func writeFileAtomic(name string, buf []byte) error {
	tmp := name + "." + data.RandIdent[string]() + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}

	_, err = f.Write(buf)
	if err == nil {
		err = f.Sync()
	}

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err == nil {
		err = os.Rename(tmp, name)
	}

	if err != nil {
		_ = os.Remove(tmp)
		return err
	}

	syncDir(filepath.Dir(name))
	return nil
}
