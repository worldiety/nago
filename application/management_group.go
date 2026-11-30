// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"fmt"
	"iter"

	"go.wdy.de/nago/application/group"
	uigroup "go.wdy.de/nago/application/group/ui"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/form"
	"go.wdy.de/nago/presentation/ui/layout"
)

// GroupManagement is a nago system(Group Management).
// It provides UseCases for creating and managing user groups.
// Groups are used to bundle users together and control access to certain pages or resources.
// They can be created, edited, and deleted via UI or code.
// Group membership is managed through UserManagement. A group may also be a member of roles, so that its members
// inherit these roles, see [UserManagement] and [RoleManagement].
// A special "System" group is created automatically for internal services
// and is not intended for real users.
type GroupManagement struct {
	UseCases group.UseCases
	Pages    uigroup.Pages
}

func (c *Configurator) GroupManagement() (GroupManagement, error) {
	if c.groupManagement == nil {
		groupStore, err := c.EntityStore(string(group.Namespace))
		if err != nil {
			return GroupManagement{}, err
		}

		groupRepo := json.NewSloppyJSONRepository[group.Group, group.ID](groupStore)

		rdb, err := c.RDB()
		if err != nil {
			return GroupManagement{}, err
		}

		rdb.RegisterStaticRule(rebac.StaticRule{
			Source:   group.Namespace,
			Relation: rebac.Member,
			Target:   user.Namespace,
		})

		c.groupManagement = &GroupManagement{
			UseCases: group.NewUseCases(c.EventBus(), groupRepo, rdb),
			Pages: uigroup.Pages{
				Groups: "admin/groups",
				Group:  "admin/groups/group",
			},
		}

		rdb.RegisterResources(c.groupManagement.UseCases.Resources)

		if _, err := c.groupManagement.UseCases.Upsert(c.SysUser(), group.Group{
			ID:          group.System,
			Name:        "System",
			Description: "Die Systemgruppe ist eine interne Gruppe, die nicht für reale Nutzer bestimmt ist und von automatisierten systemrelevanten Diensten verwendet wird.",
		}); err != nil {
			return GroupManagement{}, fmt.Errorf("cannot upsert system group: %w", err)
		}

		c.RootView(c.groupManagement.Pages.Groups, c.DecorateRootView(func(wnd core.Window) core.View {
			return layout.WithBackButton(wnd, uigroup.PageGroups(wnd, c.groupManagement.Pages, c.groupManagement.UseCases))
		}))

		c.RootView(c.groupManagement.Pages.Group, c.DecorateRootView(func(wnd core.Window) core.View {
			// resolved lazily, because the user management depends on the group management and the role
			// management, thus both are available as soon as the application runs
			users, err := c.UserManagement()
			if err != nil {
				return alert.BannerError(err)
			}

			roles, err := c.RoleManagement()
			if err != nil {
				return alert.BannerError(err)
			}

			return layout.WithBackButton(wnd, uigroup.PageGroup(wnd, c.groupManagement.Pages, c.groupManagement.UseCases, users.UseCases, roles.UseCases.FindAll))
		}))

		c.AddContextValue(core.ContextValue("nago.groups", form.AnyUseCaseList[group.Group, group.ID](func(subject auth.Subject) iter.Seq2[group.Group, error] {
			return c.groupManagement.UseCases.FindAll(subject)
		})))

		c.AddContextValue(core.ContextValue("nago.groups.find_by_id", c.groupManagement.UseCases.FindByID))
	}

	return *c.groupManagement, nil
}
