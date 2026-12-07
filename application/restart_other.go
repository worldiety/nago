// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

//go:build !unix

package application

import "log/slog"

// restartProcess cannot replace the process on this platform.
func restartProcess() {
	slog.Error("cannot restart the application on this platform, start it again to complete the restore")
}
