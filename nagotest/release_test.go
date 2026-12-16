// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest_test

import (
	"runtime"
	"testing"
	"time"
	"weak"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
)

// TestApplicationIsReleased ensures that nothing global keeps an application after the end of its test, e.g. a
// callback of [permission.OnPermissionRegistered]. Such a callback holds the ReBAC database and thus the repositories,
// which are registered as its resources. The one of the users holds the views of the accounts and thereby the
// configurator, the application and its windows including the rendered trees. Otherwise, a test process keeps each
// application, which it has ever created.
func TestApplicationIsReleased(t *testing.T) {
	type refs struct {
		cfg *application.Configurator
		app *core.Application // nil, if no application has been created
	}

	// each system, which registers a callback for permissions, and the view of an account, which is cached
	enable := func(t *testing.T, cfg *application.Configurator) user.Subject {
		t.Helper()

		configure(cfg)
		std.Must(cfg.RoleManagement())
		std.Must(cfg.TokenManagement())
		users := std.Must(cfg.UserManagement()).UseCases

		usr := std.Must(users.Create(user.SU(), user.ShortRegistrationUser{
			Firstname: "Ada",
			Lastname:  "Admin",
			Email:     "ada@" + nagotest.AccountMailDomain,
			Verified:  true,
		}))

		return std.Must(users.SubjectFromUser(user.SU(), usr.ID)).Unwrap()
	}

	for _, tt := range []struct {
		name string
		use  func(t *testing.T) refs
	}{
		{"window", func(t *testing.T) refs {
			var ada user.Subject
			app := nagotest.New(t, func(cfg *application.Configurator) {
				ada = enable(t, cfg)
			})
			w := app.Open(t, ada, "counter")
			w.Click(w.Find(nagotest.Text("increment")))
			w.Find(nagotest.Text("count: 1"))
			return refs{app.Configurator(), app.Core()}
		}},
		{"server", func(t *testing.T) refs {
			var cfg *application.Configurator
			url := nagotest.Serve(t, func(c *application.Configurator) {
				cfg = c
				enable(t, cfg)
			})

			w := nagotest.Dial(t, url, "counter")
			w.WaitFor(nagotest.Text("loaded"), 5*time.Second)
			return refs{cfg: cfg}
		}},
		{"without application", func(t *testing.T) refs {
			cfg := nagotest.NewConfigurator(t)
			enable(t, cfg)
			return refs{cfg: cfg}
		}},
		{"failed start", func(t *testing.T) (r refs) {
			defer func() {
				if recover() == nil {
					t.Error("expected that the broken role prevents the start")
				}
			}()

			nagotest.New(t, func(cfg *application.Configurator) {
				r.cfg = cfg
				configure(cfg)
				// the migration of the roles fails after the callback has been registered
				if err := blob.Put(std.Must(cfg.EntityStore(string(role.Namespace))), "broken", []byte("{")); err != nil {
					t.Fatal(err)
				}
			})
			return r
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var cfg weak.Pointer[application.Configurator]
			var app weak.Pointer[core.Application]
			var rdb weak.Pointer[rebac.DB]
			t.Run("use", func(t *testing.T) {
				r := tt.use(t)
				cfg, app, rdb = weak.Make(r.cfg), weak.Make(r.app), weak.Make(std.Must(r.cfg.RDB()))
			})

			// goroutines of the application may still be about to return
			for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				runtime.GC()
				if cfg.Value() == nil && app.Value() == nil && rdb.Value() == nil {
					return
				}

				if time.Now().After(deadline) {
					t.Fatalf("still reachable after the end of the test: configurator=%v application=%v rebac=%v",
						cfg.Value() != nil, app.Value() != nil, rdb.Value() != nil)
				}
			}
		})
	}
}
