// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package backup

import (
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The entries of a backup: the manifest and the files of the data directory below dataPrefix.
const (
	manifestName = "nago-backup.json"
	dataPrefix   = "data/"
	// formerIndexName is the index of the former format, which a restore rejects.
	formerIndexName = "index.json"
)

const (
	manifestFormat = "nago-backup"
	// manifestVersion is the version of the format, which a backup writes. A restore rejects a newer one.
	manifestVersion = 2
)

// Manifest describes a backup.
type Manifest struct {
	// Format is always "nago-backup".
	Format string `json:"format"`
	// Version is the version of the format, 2 at least.
	Version int `json:"version"`
	// Application identifies the application, which has written the backup, see [Settings.Application].
	Application string `json:"application"`
	// CreatedAt is the time, at which the backup has started.
	CreatedAt time.Time `json:"createdAt"`
	// Files counts the files of the data directory in the backup.
	Files int64 `json:"files"`
	// Bytes is the size of the files of the data directory in the backup.
	Bytes int64 `json:"bytes"`
}

// Stereotype tells, how a store keeps its entries, e.g. for the data inspector.
type Stereotype string

const (
	StereotypeDocument Stereotype = "document"
	StereotypeBlob     Stereotype = "blob"
)

// Staged is a backup, which [Restore] has unpacked.
type Staged struct {
	Manifest Manifest `json:"manifest"`
	// OtherApplication tells, whether another application has written the backup.
	OtherApplication bool `json:"otherApplication"`
}

// The entries of the directory of the restores in the data directory.
const (
	// restoreDir is the directory of the restores in the data directory. It is always local.
	restoreDir = "restore"
	// stagingDir holds the files of the unpacked backup.
	stagingDir = "staging"
	// stagedName holds the [Staged] of a completely unpacked backup.
	stagedName = "staged.json"
	// stateName holds the progress of a confirmed restore, see [ApplyPending].
	stateName = "state"
	// previousDir holds the former data, until the application has started with the restored one.
	previousDir = "previous"
	// trashPrefix starts the names of the directories, which [Finish] removes in the background.
	trashPrefix = "trash-"
	// uploadPrefix starts the names of the copies of uploads, which cannot be read at random.
	uploadPrefix = "upload-"
)

// The progress of a confirmed restore, which the state file holds.
const (
	// stateStaged: the backup is unpacked and confirmed, the data is unchanged.
	stateStaged = "staged"
	// stateCleared: the data is in previousDir, the files of the backup are moving into the data directory.
	stateCleared = "cleared"
	// stateSwapped: the restored data is in place, the former data waits in previousDir for a successful start.
	stateSwapped = "swapped"
)

// isLocal tells, whether the entry of the data directory at rel, separated by slashes, belongs to the installation
// and not to its data, see [Settings.Local].
func isLocal(local []string, rel string) bool {
	top, _, _ := strings.Cut(rel, "/")
	return top == restoreDir || slices.Contains(local, top)
}

// validName tells, whether rel, separated by slashes, is a clean, relative path, which stays within its directory.
func validName(rel string) bool {
	return rel != "" && path.Clean(rel) == rel && !strings.Contains(rel, `\`) && filepath.IsLocal(filepath.FromSlash(rel))
}
