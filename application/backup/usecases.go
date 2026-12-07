// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package backup saves the data directory of an application into a zip file and restores it.
//
// A backup contains every file of the data directory except the local ones, see [Settings.Local], e.g. the master key.
// The owner of a directory, whose files only it can copy consistently, e.g. a database, copies them as a [Source].
//
// A restore never changes the data of a running application. [Restore] unpacks a backup into a directory beside the
// data, [ApplyRestore] confirms it and restarts the application, and the start moves the data aside and the unpacked
// backup into its place, before anything opens a file of the data directory, see [ApplyPending]. Once the application
// has started, [Finish] removes the former data.
package backup

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob/crypto"
	"go.wdy.de/nago/presentation/core"
)

type ExportMasterKey func(subject auth.Subject) (string, error)
type ReplaceMasterKey func(subject auth.Subject, key string) error

// Backup writes a zip file with the data directory into dst.
type Backup func(ctx context.Context, subject auth.Subject, dst io.Writer) error

// Restore unpacks the backup of src beside the data and returns what it holds, replacing a backup, which it has
// unpacked before. It does not change the data, see [ApplyRestore]. It rejects a backup of the former format, which
// had an index.json instead of a manifest.
type Restore func(ctx context.Context, subject auth.Subject, src io.Reader) (Staged, error)

// FindStaged returns the backup, which [Restore] has unpacked and which waits for [ApplyRestore] or [DiscardRestore].
type FindStaged func(subject auth.Subject) (option.Opt[Staged], error)

// ApplyRestore lets the next start replace the data by the backup, which [Restore] has unpacked, and restarts the
// application, see [Settings.Restart].
type ApplyRestore func(subject auth.Subject) error

// DiscardRestore removes the backup, which [Restore] has unpacked.
type DiscardRestore func(subject auth.Subject) error

type UseCases struct {
	Backup           Backup
	Restore          Restore
	FindStaged       FindStaged
	ApplyRestore     ApplyRestore
	DiscardRestore   DiscardRestore
	ExportMasterKey  ExportMasterKey
	ReplaceMasterKey ReplaceMasterKey
}

// AddFunc adds a file to a backup, whose content it reads from r before it returns. name is the path of the file
// relative to the directory of the [Source], separated by slashes, and size its expected length.
type AddFunc func(name string, size int64, r io.Reader) error

// A Source is a directory of the data directory, whose files only its owner can copy consistently, e.g. a database.
type Source struct {
	// Dir is the path of the directory relative to the data directory, separated by slashes, e.g. "tdb".
	Dir string
	// Copy calls add for each file of a consistent image of the directory.
	Copy func(ctx context.Context, add AddFunc) error
}

// Settings tell the use cases, where the data is and what belongs to it.
type Settings struct {
	// DataDir is the data directory of the application.
	DataDir string
	// Application identifies the application, which writes a backup. A restore tells, whether a backup comes from
	// another application.
	Application string
	// Local are the names of the entries of DataDir, which belong to the installation and not to its data, e.g. the
	// master key: a backup leaves them out and a restore keeps them. The directory of the restores is always local.
	Local []string
	// Sources returns the directories, which only their owners can copy consistently. A backup copies the other
	// files as they are. Nil means none.
	Sources func() ([]Source, error)
	// Restart ends the application and starts it again, so that the start applies a restore. It must return at once.
	Restart func()
}

func NewUseCases(s Settings, getCryptoKey func() crypto.EncryptionKey, setCryptoKey func(crypto.EncryptionKey)) UseCases {
	r := &restorer{settings: s}
	return UseCases{
		Backup:           NewBackup(s),
		Restore:          r.restore,
		FindStaged:       r.findStaged,
		ApplyRestore:     r.apply,
		DiscardRestore:   r.discard,
		ExportMasterKey:  NewExportMasterKey(getCryptoKey),
		ReplaceMasterKey: NewImportMasterKey(setCryptoKey),
	}
}

func AsBackupFile(ctx context.Context, subject auth.Subject, backup Backup) core.File {
	return backupFile{
		backup:  backup,
		subject: subject,
		ctx:     ctx,
	}
}

type backupFile struct {
	backup  Backup
	subject auth.Subject
	ctx     context.Context
}

func (b backupFile) Open() (io.ReadCloser, error) {
	return nil, fmt.Errorf("unsupported operation")
}

func (b backupFile) Name() string {
	return fmt.Sprintf("backup_%s.zip", time.Now().Format(time.RFC3339))
}

func (b backupFile) MimeType() (string, bool) {
	return "application/zip", true
}

func (b backupFile) Size() (int64, bool) {
	return 0, false
}

func (b backupFile) Transfer(dst io.Writer) (int64, error) {
	err := b.backup(b.ctx, b.subject, dst)
	return 0, err
}
