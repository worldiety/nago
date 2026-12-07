// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/backup"
	uibackup "go.wdy.de/nago/application/backup/ui"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/blob/crypto"
	blobfs "go.wdy.de/nago/pkg/blob/fs"
	"go.wdy.de/nago/pkg/blob/tdb"
	"go.wdy.de/nago/pkg/ndb"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui/layout"
)

// BackupManagement is a nago system(Backup Management).
// It provides access to backup and restore functionality in Nago.
//
// It includes use cases for creating backups, restoring from backups, exporting the master key,
// and replacing the master key.
//
// UseCases:
//   - Backup: Writes a zip with the files of the data directory. Encrypted stores remain encrypted; the master key is not included.
//   - Restore, FindStaged, ApplyRestore, DiscardRestore: Unpack a backup beside the data and let the next start replace the data by it. Encrypted stores require the master key.
//   - ExportMasterKey: Returns the current Nago master key, required to decrypt encrypted stores in backups.
//   - ReplaceMasterKey: Replaces the current master key. Encrypted stores can only be decrypted after restart with the new key.
type BackupManagement struct {
	UseCases backup.UseCases
	Pages    uibackup.Pages
}

// The entries of the data directory, which belong to the installation and not to its data, see
// [backup.Settings.Local].
const (
	dataDirTmp = "tmp"
	dataDirAdm = "adm"
)

var localDataDirEntries = []string{fileNagoMasterKey, dataDirTmp, dataDirAdm}

// restartDelay lets the window, which has confirmed a restore, show its message, before the connection breaks.
const restartDelay = time.Second

func (c *Configurator) BackupManagement() (BackupManagement, error) {
	if c.backupManagement == nil {
		c.backupManagement = &BackupManagement{
			UseCases: backup.NewUseCases(
				backup.Settings{
					DataDir:     c.DataDir(),
					Application: string(c.ApplicationID()),
					Local:       localDataDirEntries,
					Sources:     c.backupSources,
					Restart:     c.requestRestart,
				},
				func() crypto.EncryptionKey {
					return option.Must(c.MasterKey())
				},
				func(key crypto.EncryptionKey) {
					option.MustZero(c.WriteMasterKey(key))
					if s := c.sessionManagement; s != nil {
						if err := s.UseCases.Clear(); err != nil {
							slog.Error("failed to clear session storage after setting masterkey", "err", err.Error())
							return
						}
					}
				},
			),
			Pages: uibackup.Pages{
				BackupAndRestore: "admin/backup-and-restore",
			},
		}

		c.RootViewWithDecoration(c.backupManagement.Pages.BackupAndRestore, func(wnd core.Window) core.View {
			return layout.WithBackButton(wnd, uibackup.BackupAndRestorePage(wnd, c.backupManagement.UseCases))
		})
	}

	return *c.backupManagement, nil
}

// AddBackupSource lets every backup copy the directory src.Dir of the data directory with src.Copy, e.g. the files of
// a database of the application, which only the application can copy consistently, see [backup.Source]. The source
// contributes every file of its directory; the backup copies none of them as it is. A backup copies the sources of
// Nago first, then the added ones in their order, each at a moment of its own, and then every other file as it is.
//
// It rejects an empty directory, the data directory itself, a directory which is not a clean relative path within the
// data directory, separated by slashes, an entry of the data directory which a backup leaves out, e.g. tmp, and a
// directory which overlaps with a source added before: the same directory, one within it or one which contains it. A
// backup fails, if an added source overlaps with a source of Nago, e.g. the entity stores in tdb, the file stores in
// files or an ndb database opened with [Configurator.OpenNDB]. It is typically called while configuring, before those
// exist.
func (c *Configurator) AddBackupSource(src backup.Source) error {
	dir := src.Dir
	switch {
	case dir == "":
		return fmt.Errorf("backup source: empty directory")
	case dir == ".":
		// it would overlap with every other source, but no comparison of the paths sees that
		return fmt.Errorf("backup source %q: the whole data directory", dir)
	case src.Copy == nil:
		return fmt.Errorf("backup source %q: no Copy", dir)
	case strings.Contains(dir, `\`) || path.Clean(dir) != dir || !filepath.IsLocal(filepath.FromSlash(dir)):
		return fmt.Errorf("backup source %q: not a clean relative path within the data directory, separated by slashes", dir)
	}

	top, _, _ := strings.Cut(dir, "/")
	if top == backupRestoreDir || slices.Contains(localDataDirEntries, top) {
		return fmt.Errorf("backup source %q: a backup leaves out %s", dir, top)
	}

	c.backupSourcesMutex.Lock()
	defer c.backupSourcesMutex.Unlock()

	for _, other := range c.addedBackupSources {
		if backupDirsOverlap(dir, other.Dir) {
			return fmt.Errorf("backup source %q overlaps with the source %q", dir, other.Dir)
		}
	}

	c.addedBackupSources = append(c.addedBackupSources, src)
	return nil
}

// backupRestoreDir is the directory of the restores in the data directory, which a backup always leaves out.
const backupRestoreDir = "restore"

// backupDirsOverlap tells, whether the clean directories a and b, separated by slashes, are the same or one contains
// the other, segment by segment.
func backupDirsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// backupSources returns the directories of the data directory, which a backup copies consistently: the entity
// stores at one moment, each file store and each engine instance of an open ndb database at a moment of its own, and
// then the sources of the application, see [Configurator.AddBackupSource].
func (c *Configurator) backupSources() ([]backup.Source, error) {
	sources, err := c.nagoBackupSources()
	if err != nil {
		return nil, err
	}

	c.backupSourcesMutex.Lock()
	added := slices.Clone(c.addedBackupSources)
	c.backupSourcesMutex.Unlock()

	for _, src := range added {
		for _, own := range sources {
			if backupDirsOverlap(src.Dir, own.Dir) {
				return nil, fmt.Errorf("the backup source %q of the application overlaps with %q of Nago", src.Dir, own.Dir)
			}
		}
	}

	return append(sources, added...), nil
}

// nagoBackupSources returns the sources of Nago itself, see [Configurator.backupSources].
func (c *Configurator) nagoBackupSources() ([]backup.Source, error) {
	s, err := c.Stores()
	if err != nil {
		return nil, err
	}

	stores, ok := s.(*LocalStores)
	if !ok {
		return nil, fmt.Errorf("cannot back up stores of type %T", s)
	}

	dataDir := c.DataDir()
	var sources []backup.Source
	if rel, ok := relativeToDataDir(dataDir, stores.tdbRootDir); ok {
		sources = append(sources, backup.Source{
			Dir: rel,
			Copy: func(ctx context.Context, add backup.AddFunc) error {
				return stores.backupTDB(add)
			},
		})
	}

	if rel, ok := relativeToDataDir(dataDir, stores.blobBucketRootDir); ok {
		sources = append(sources, backup.Source{Dir: rel, Copy: stores.backupFileStores})
	}

	// after the entity stores, so that a cursor of a consumer, which an entity store keeps, is not ahead of its log
	for _, inst := range c.NDBInstances() {
		if rel, ok := relativeToDataDir(dataDir, inst.Path); ok {
			db := inst.DB
			sources = append(sources, backup.Source{
				Dir: rel,
				Copy: func(ctx context.Context, add backup.AddFunc) error {
					return db.Snapshot(ctx, ndb.SnapshotAdd(add))
				},
			})
		}
	}

	return sources, nil
}

// relativeToDataDir returns the path of dir relative to the data directory, separated by slashes, if dir is within.
func relativeToDataDir(dataDir, dir string) (string, bool) {
	rel, err := filepath.Rel(dataDir, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}

	return filepath.ToSlash(rel), true
}

// backupTDB calls add with the files of a consistent image of the entity stores, see [tdb.DB.Backup].
func (s *LocalStores) backupTDB(add func(name string, size int64, r io.Reader) error) error {
	s.mutex.Lock()
	db := s.db
	s.mutex.Unlock()

	if db == nil {
		return tdb.ErrClosed
	}

	return db.Backup(add)
}

// backupFileStores calls add with the files of every file store, each consistent at a moment of its own, see
// [fs.BlobStore.Backup]. It opens the file stores, which are not open yet, so that nothing writes into them meanwhile.
func (s *LocalStores) backupFileStores(ctx context.Context, add backup.AddFunc) error {
	entries, err := os.ReadDir(s.blobBucketRootDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return err
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		name := e.Name()
		store, err := s.Open(name, blob.OpenStoreOptions{Type: blob.FileStore})
		if err != nil {
			return fmt.Errorf("cannot open file store %s: %w", name, err)
		}

		fileStore, ok := store.(*blobfs.BlobStore)
		if !ok {
			return fmt.Errorf("cannot back up file store %s of type %T", name, store)
		}

		err = fileStore.Backup(ctx, func(file string, size int64, r io.Reader) error {
			return add(name+"/"+file, size, r)
		})

		if err != nil {
			return fmt.Errorf("cannot back up file store %s: %w", name, err)
		}
	}

	return nil
}

// applyPendingRestore completes a confirmed restore of the data directory dir once, before anything opens a file of
// it, see [backup.ApplyPending]. A failure ends the process, because the data may be incomplete; the next start
// continues.
func (c *Configurator) applyPendingRestore(dir string) {
	c.restoreMutex.Lock()
	defer c.restoreMutex.Unlock()

	if c.restoreChecked[dir] {
		return
	}

	if _, err := backup.ApplyPending(dir, localDataDirEntries); err != nil {
		panic(fmt.Errorf("cannot complete the restore of the data directory %s: %w", dir, err))
	}

	if c.restoreChecked == nil {
		c.restoreChecked = map[string]bool{}
	}

	c.restoreChecked[dir] = true
}

// requestRestart ends the application like a SIGTERM, after a short delay, and lets [Application.Run] start it
// again.
func (c *Configurator) requestRestart() {
	c.restart.Store(true)
	time.AfterFunc(restartDelay, c.done)
}
