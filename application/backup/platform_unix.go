// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

//go:build linux || darwin

package backup

import (
	"os"
	"syscall"
)

// freeSpace returns the bytes, which the file system of dir has free for the process.
func freeSpace(dir string) (uint64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}

	return uint64(st.Bavail) * uint64(st.Bsize), true
}

// syncFilesystems writes the cached changes of all files to disk.
func syncFilesystems() {
	syscall.Sync()
}

// syncDir makes the renames within dir durable.
func syncDir(dir string) {
	f, err := os.Open(dir)
	if err != nil {
		return
	}

	_ = f.Sync()
	_ = f.Close()
}
