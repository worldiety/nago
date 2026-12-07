// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

//go:build !linux && !darwin

package backup

// freeSpace does not know the free space on this platform.
func freeSpace(dir string) (uint64, bool) {
	return 0, false
}

// syncFilesystems does nothing on this platform.
func syncFilesystems() {}

// syncDir does nothing on this platform.
func syncDir(dir string) {}
