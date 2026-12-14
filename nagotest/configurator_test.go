// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest_test

import (
	"context"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/std"
)

// TestNewConfiguratorCloses ensures that a test, which never closes anything, leaves nothing open: the next one opens
// the same directory, which is refused as long as the stores of the former one are open.
func TestNewConfiguratorCloses(t *testing.T) {
	dir := t.TempDir()

	for _, tt := range []struct {
		name string
		use  func(cfg *application.Configurator) error
	}{
		{"stores", func(cfg *application.Configurator) error { return nil }},
		{"databases", func(cfg *application.Configurator) error {
			_, err := cfg.NDB()
			return err
		}},
		{"application", func(cfg *application.Configurator) error {
			cfg.SetApplicationID("de.worldiety.configuratortest")
			_, err := cfg.NewInProcessApplication()
			return err
		}},
		{"databases of an application", func(cfg *application.Configurator) error {
			cfg.SetApplicationID("de.worldiety.configuratortest")
			if _, err := cfg.NewInProcessApplication(); err != nil {
				return err
			}
			_, err := cfg.NDB() // e.g. by the first view, which needs it
			return err
		}},
		{"destroyed application", func(cfg *application.Configurator) error {
			cfg.SetApplicationID("de.worldiety.configuratortest")
			app, err := cfg.NewInProcessApplication()
			if err == nil {
				app.Destroy()
			}
			return err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			destroyed := 0
			var cfg *application.Configurator
			t.Run("test", func(t *testing.T) {
				cfg = nagotest.NewConfigurator(t)
				cfg.SetDataDir(dir)
				cfg.OnDestroy(func() { destroyed++ })

				if err := blob.Put(std.Must(cfg.EntityStore("my.entities")), "key", []byte(tt.name)); err != nil {
					t.Fatal(err)
				}
				if err := blob.Put(std.Must(cfg.FileStore("my.files")), "key", []byte(tt.name)); err != nil {
					t.Fatal(err)
				}
				if err := tt.use(cfg); err != nil {
					t.Fatal(err)
				}
			})

			if destroyed != 1 {
				t.Errorf("expected a single call of OnDestroy, got %d", destroyed)
			}
			if n := len(cfg.NDBInstances()); n != 0 {
				t.Errorf("expected no open databases, got %d", n)
			}
			if err := cfg.Context().Err(); err != context.Canceled {
				t.Errorf("expected the context of the configurator to be canceled, got %v", err)
			}

			next := nagotest.NewConfigurator(t)
			next.SetDataDir(dir)
			store, err := next.EntityStore("my.entities")
			if err != nil {
				t.Fatalf("the stores of the former configurator are still open: %v", err)
			}
			if got := std.Must(blob.Get(store, "key")).UnwrapOr(nil); string(got) != tt.name {
				t.Errorf("expected the value of the former configurator, got %q", got)
			}
			if _, err := next.FileStore("my.files"); err != nil {
				t.Errorf("the files of the former configurator are still open: %v", err)
			}
		})
	}
}
