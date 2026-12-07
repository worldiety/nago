// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

//go:build unix

package application

import (
	"log/slog"
	"os"
	"syscall"
)

// restartProcess replaces the process by a new one of the same executable, arguments and environment. It keeps the
// process id, thus systemd, Kubernetes or a hub see no end. It returns only, if it cannot.
func restartProcess() {
	exe, err := os.Executable()
	if err == nil {
		slog.Warn("restarting the application", "executable", exe)
		err = syscall.Exec(exe, os.Args, os.Environ())
	}

	slog.Error("cannot restart the application, start it again to complete the restore", "err", err)
}
