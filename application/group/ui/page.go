// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uigroup

import (
	"strings"

	"github.com/worldiety/i18n"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/localization/rstring"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/dataview"
	"go.wdy.de/nago/presentation/ui/tags"
	"golang.org/x/text/language"
)

var (
	StrGroups      = i18n.MustString("nago.group.ui.groups", i18n.Values{language.German: "Gruppen", language.English: "Groups"})
	StrCreateGroup = i18n.MustString("nago.group.ui.create", i18n.Values{language.German: "Gruppe erstellen", language.English: "Create group"})
	StrOrigin      = i18n.MustString("nago.group.ui.origin", i18n.Values{language.German: "Herkunft", language.English: "Origin"})
	StrDirectory   = i18n.MustString("nago.group.ui.directory", i18n.Values{language.German: "Verzeichnisdienst", language.English: "Directory service"})

	StrProvisionedHint = i18n.MustString("nago.group.ui.provisioned_hint", i18n.Values{
		language.German:  "Wird über den Verzeichnisdienst verwaltet.",
		language.English: "Managed by the directory service.",
	})

	StrProvisionedDeleteHint = i18n.MustString("nago.group.ui.provisioned_delete_hint", i18n.Values{
		language.German:  "Die Gruppe wird über den Verzeichnisdienst verwaltet und lässt sich nur dort löschen.",
		language.English: "The group is managed by the directory service and can only be deleted there.",
	})
)

type Pages struct {
	// Groups lists all groups.
	Groups core.NavigationPath
	// Group shows a single group, which is given by the value "group".
	Group core.NavigationPath
}

// PageGroups lists the groups. A group, which is managed by an external directory, is marked as such and cannot be
// deleted here.
func PageGroups(wnd core.Window, pages Pages, useCases group.UseCases) core.View {
	if err := wnd.Subject().Audit(group.PermFindAll); err != nil {
		return alert.BannerError(err)
	}

	createPresented := core.AutoState[bool](wnd)

	return ui.VStack(
		dialogCreate(wnd, pages, useCases, createPresented),
		ui.H1(StrGroups.Get(wnd)),
		dataview.FromData(wnd, dataview.Data[group.Group, group.ID]{
			FindAll: func(yield func(group.ID, error) bool) {
				for grp, err := range useCases.FindAll(wnd.Subject()) {
					if !yield(grp.ID, err) {
						return
					}
				}
			},
			FindByID: func(id group.ID) (option.Opt[group.Group], error) {
				return useCases.FindByID(wnd.Subject(), id)
			},
			AccessibilityLabel: func(obj group.Group) string {
				return obj.String()
			},
			Fields: []dataview.Field[group.Group]{
				{
					ID:   "name",
					Name: rstring.LabelName.Get(wnd),
					Map: func(obj group.Group) core.View {
						return ui.Text(obj.Name).AccessibilityLabel(string(obj.ID))
					},
					Comparator: func(a, b group.Group) int {
						return strings.Compare(a.Name, b.Name)
					},
				},
				{
					ID:   "description",
					Name: rstring.LabelDescription.Get(wnd),
					Map: func(obj group.Group) core.View {
						return ui.Text(obj.Description)
					},
				},
				{
					ID:   "origin",
					Name: StrOrigin.Get(wnd),
					Map: func(obj group.Group) core.View {
						// shown up front, so that it is obvious why the members cannot be changed or the group
						// cannot be deleted
						if !obj.Provisioned {
							return nil
						}

						return tags.StatusBadge(ui.I0, StrDirectory.Get(wnd))
					},
				},
			},
		}).Search(true).
			NextActionIndicator(true).
			Action(func(e group.Group) {
				wnd.Navigation().ForwardTo(pages.Group, core.Values{"group": string(e.ID)})
			}).
			CreateActionWithLabel(func() {
				createPresented.Set(true)
			}, StrCreateGroup.Get(wnd), StrCreateGroup.Get(wnd)).
			SelectOptions(
				dataview.NewSelectOptionDelete[group.ID](wnd, func(selected []group.ID) error {
					// the directory owns a provisioned group, which would come back with its next synchronization
					// anyway. Checking all of them first refuses the bulk delete before anything is removed.
					for _, id := range selected {
						optGroup, err := useCases.FindByID(wnd.Subject(), id)
						if err != nil {
							return err
						}

						if optGroup.IsSome() && optGroup.Unwrap().Provisioned {
							// a localized error is shown as is, other errors are hidden behind a generic message
							return std.NewLocalizedError(optGroup.Unwrap().String(), StrProvisionedDeleteHint.Get(wnd))
						}
					}

					for _, id := range selected {
						if err := useCases.Delete(wnd.Subject(), id); err != nil {
							return err
						}
					}

					return nil
				}),
			),
	).FullWidth().
		Alignment(ui.Leading)
}

func dialogCreate(wnd core.Window, pages Pages, useCases group.UseCases, presented *core.State[bool]) core.View {
	if !presented.Get() {
		return nil
	}

	name := core.AutoState[string](wnd)
	desc := core.AutoState[string](wnd)
	errState := core.AutoState[error](wnd)

	return alert.Dialog(
		StrCreateGroup.Get(wnd),
		ui.VStack(
			ui.If(errState.Get() != nil, alert.BannerError(errState.Get())),
			ui.TextField(rstring.LabelName.Get(wnd), name.Get()).
				InputValue(name).
				FullWidth(),
			ui.TextField(rstring.LabelDescription.Get(wnd), desc.Get()).
				InputValue(desc).
				Lines(3).
				FullWidth(),
		).Gap(ui.L16).FullWidth(),
		presented,
		alert.Closeable(),
		alert.Cancel(nil),
		alert.Create(func() (close bool) {
			if strings.TrimSpace(name.Get()) == "" {
				errState.Set(std.NewLocalizedError(rstring.LabelName.Get(wnd), rstring.LabelValueMustNotBeEmpty.Get(wnd)))
				return false
			}

			id, err := useCases.Create(wnd.Subject(), group.Group{Name: strings.TrimSpace(name.Get()), Description: desc.Get()})
			errState.Set(err)
			if err != nil {
				return false
			}

			// the members and roles of a new group are the next thing to do
			wnd.Navigation().ForwardTo(pages.Group, core.Values{"group": string(id)})
			return true
		}),
	)
}
