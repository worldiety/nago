// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package cfgscim enables the SCIM 2.0 provisioning of package [scim]: the endpoints, which a directory like
// Microsoft Entra ID calls, the page for the administrators and the daily deletion of accounts at their deletion
// mark.
package cfgscim

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"strings"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/admin"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/scheduler"
	cfgscheduler "go.wdy.de/nago/application/scheduler/cfg"
	"go.wdy.de/nago/application/scim"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/presentation/core"
)

// DefaultBasePath of the endpoints. The tenant URL for Microsoft Entra ID is https://<instance>/scim/v2.
const DefaultBasePath = "scim/v2"

// DeleteDueScheduler is the id of the daily job, which deletes the accounts at their deletion mark.
const DeleteDueScheduler scheduler.ID = "nago.user.delete_due"

var PermManage = permission.Declare[scim.Counts]("nago.scim.manage", "Verzeichnisabgleich verwalten", "Träger dieser Berechtigung können die SCIM-Seite öffnen, Tokens für den Verzeichnisdienst erzeugen und die Einstellungen ändern.")

// Options are decided by the developer. Everything an administrator decides is part of [scim.Settings].
type Options struct {
	// BasePath of the endpoints without leading slash, default [DefaultBasePath].
	BasePath string
}

type Pages struct {
	SCIM core.NavigationPath
}

type Management struct {
	UseCases scim.UseCases
	Pages    Pages
	BasePath string
}

// Enable installs the SCIM provisioning. A second invocation returns the installed module.
func Enable(cfg *application.Configurator, opts Options) (Management, error) {
	management, ok := core.FromContext[Management](cfg.Context(), "")
	if ok {
		return management, nil
	}

	users, err := cfg.UserManagement()
	if err != nil {
		return Management{}, fmt.Errorf("scim requires the user management: %w", err)
	}

	groups, err := cfg.GroupManagement()
	if err != nil {
		return Management{}, fmt.Errorf("scim requires the group management: %w", err)
	}

	settings, err := cfg.SettingsManagement()
	if err != nil {
		return Management{}, fmt.Errorf("scim requires the settings management: %w", err)
	}

	tokens, err := cfg.TokenManagement()
	if err != nil {
		return Management{}, fmt.Errorf("scim requires the token management: %w", err)
	}

	rdb, err := cfg.RDB()
	if err != nil {
		return Management{}, err
	}

	userRecords, err := application.JSONRepository[scim.UserRecord, user.ID](cfg, "nago.scim.users")
	if err != nil {
		return Management{}, err
	}

	groupRecords, err := application.JSONRepository[scim.GroupRecord, group.ID](cfg, "nago.scim.groups")
	if err != nil {
		return Management{}, err
	}

	uc := scim.NewUseCases(scim.Deps{
		Users:             userRecords,
		Groups:            groupRecords,
		LoadGlobal:        settings.UseCases.LoadGlobal,
		FindProvisionable: users.UseCases.FindProvisionable,
		Provision:         users.UseCases.Provision,
		Unprovision:       users.UseCases.Unprovision,
		FindUserByID:      users.UseCases.FindByID,
		CreateGroup:       groups.UseCases.Create,
		UpdateGroup:       groups.UseCases.Update,
		DeleteGroup:       groups.UseCases.Delete,
		FindGroupByID:     groups.UseCases.FindByID,
		RDB:               rdb,
	})

	// a deleted account or group is not provisioned anymore, the directory gets a 404 for it
	events.SubscribeFor(cfg.EventBus(), func(evt user.Deleted) {
		if err := userRecords.DeleteByID(evt.ID); err != nil {
			slog.Error("scim: cannot delete the record of a deleted account", "user", evt.ID, "err", err)
		}
	})

	events.SubscribeFor(cfg.EventBus(), func(evt group.Deleted) {
		if err := groupRecords.DeleteByID(evt.Group); err != nil {
			slog.Error("scim: cannot delete the record of a deleted group", "group", evt.Group, "err", err)
		}
	})

	basePath := strings.Trim(cmp.Or(opts.BasePath, DefaultBasePath), "/")
	management = Management{
		UseCases: uc,
		Pages:    Pages{SCIM: "admin/scim"},
		BasePath: basePath,
	}

	cfg.HandleFunc("/"+basePath, (&handler{basePath: basePath, uc: uc, authenticate: tokens.UseCases.AuthenticateSubject}).ServeHTTP)

	if err := enableDeletion(cfg, users.UseCases.DeleteDue); err != nil {
		return Management{}, err
	}

	cfg.RootViewWithDecoration(management.Pages.SCIM, func(wnd core.Window) core.View {
		return page(wnd, pageDeps{
			management:  management,
			tenantURL:   string(cfg.ContextPathURI(basePath, nil)),
			createToken: tokens.UseCases.Create,
			loadGlobal:  settings.UseCases.LoadGlobal,
			storeGlobal: settings.UseCases.StoreGlobal,
			findAll:     users.UseCases.FindAll,
		})
	})

	cfg.AddAdminCenterGroup(func(subject auth.Subject) admin.Group {
		return admin.Group{
			Title: "Nutzerverwaltung",
			Entries: []admin.Card{{
				Title:      "Verzeichnisabgleich (SCIM)",
				Text:       "Konten und Gruppen aus Microsoft Entra ID oder einem anderen Verzeichnisdienst bereitstellen lassen.",
				Target:     management.Pages.SCIM,
				Permission: PermManage,
			}},
		}
	})

	cfg.AddContextValue(core.ContextValue("nago.scim.management", management))

	return management, nil
}

// enableDeletion schedules the daily deletion of the accounts at their deletion mark.
func enableDeletion(cfg *application.Configurator, deleteDue user.DeleteDue) error {
	schedulers, err := cfgscheduler.Enable(cfg)
	if err != nil {
		return fmt.Errorf("scim requires the scheduler: %w", err)
	}

	return schedulers.UseCases.Configure(user.SU(), scheduler.Options{
		ID:          DeleteDueScheduler,
		Name:        "Konten zum Löschdatum löschen",
		Description: "Löscht täglich die Konten, deren Löschmarkierung erreicht ist, etwa nach der Deaktivierung durch den Verzeichnisdienst.",
		Kind:        scheduler.Cron,
		Defaults: scheduler.Settings{
			CronHour: 3,
			CatchUp:  true,
		},
		Durable: true,
		Runner: func(ctx context.Context) error {
			n, err := deleteDue(user.SU())
			if n > 0 {
				slog.Info("deleted accounts at their deletion mark", "count", n)
			}

			return err
		},
	})
}
