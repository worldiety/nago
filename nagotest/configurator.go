// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest

import (
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/internal/testseam"
)

// NewConfigurator returns a configurator for a test, which needs stores, repositories or systems of nago, but no
// windows, e.g. by [application.Configurator.EntityStore]. Use [New] for a test of views and [IAM] for one with
// accounts.
//
// The data directory is a new temporary directory of the test, unless the test sets another one. When the test and all
// its subtests complete, everything is closed, which the configurator has opened, including an application created
// from it. A configurator of [application.NewConfigurator], whose stores are never closed, crashes the test process
// instead: "lockedfile.File … became unreachable without a call to Close", as soon as the garbage collector finds it.
func NewConfigurator(t testing.TB) *application.Configurator {
	t.Helper()

	cfg := application.NewConfigurator()
	cfg.SetDataDir(t.TempDir())

	// registered after t.TempDir, thus the files are closed before the directory is removed
	t.Cleanup(func() {
		if err := testseam.Release(cfg); err != nil {
			t.Errorf("nagotest: cannot release the configurator: %v", err)
		}
	})

	return cfg
}
