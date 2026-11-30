// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package uimembers provides the [Editor], which shows and changes the users who are members of something, e.g. of
// a group or of a role. It is a package of its own and not part of uiuser, because the pages of groups and roles use
// it, while uiuser depends on these pages through the admin center.
package uimembers

import (
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/worldiety/i18n"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/image"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/data/rquery"
	"go.wdy.de/nago/pkg/xstrings"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	heroSolid "go.wdy.de/nago/presentation/icons/hero/solid"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/avatar"
	"go.wdy.de/nago/presentation/ui/list"
	"go.wdy.de/nago/presentation/ui/picker"
	"golang.org/x/text/language"
)

var (
	StrAddMembers        = i18n.MustString("nago.iam.members.add", i18n.Values{language.German: "Mitglieder hinzufügen", language.English: "Add members"})
	StrRemove            = i18n.MustString("nago.iam.members.remove", i18n.Values{language.German: "Entfernen", language.English: "Remove"})
	StrRemoveX           = i18n.MustVarString("nago.iam.members.remove_x", i18n.Values{language.German: "{name} entfernen", language.English: "Remove {name}"})
	StrRemoveMembers     = i18n.MustString("nago.iam.members.remove_title", i18n.Values{language.German: "Mitglieder entfernen", language.English: "Remove members"})
	StrRemoveMembersDesc = i18n.MustQuantityString("nago.iam.members.remove_desc", i18n.QValues{
		language.German:  i18n.Quantities{One: "Soll das ausgewählte Mitglied entfernt werden?", Other: "Sollen die {amount} ausgewählten Mitglieder entfernt werden?"},
		language.English: i18n.Quantities{One: "Remove the selected member?", Other: "Remove the {amount} selected members?"},
	})
	StrRemoveSelected = i18n.MustVarString("nago.iam.members.remove_selected", i18n.Values{language.German: "{num} ausgewählte entfernen", language.English: "Remove {num} selected"})
	StrNoneSelected   = i18n.MustString("nago.iam.members.none_selected", i18n.Values{language.German: "keine Mitglieder ausgewählt", language.English: "no members selected"})
	StrSelectAll      = i18n.MustString("nago.iam.members.select_all", i18n.Values{language.German: "alle angezeigten Mitglieder wählen", language.English: "select all shown members"})
	StrSearch         = i18n.MustString("nago.iam.members.search", i18n.Values{language.German: "Mitglieder durchsuchen", language.English: "Search members"})
	StrXMembers       = i18n.MustQuantityString("nago.iam.members.x_members", i18n.QValues{
		language.German:  i18n.Quantities{One: "{amount} Mitglied", Other: "{amount} Mitglieder"},
		language.English: i18n.Quantities{One: "{amount} member", Other: "{amount} members"},
	})
	StrXOfYMembers   = i18n.MustVarString("nago.iam.members.x_of_y", i18n.Values{language.German: "{visible} von {total} Mitgliedern angezeigt", language.English: "{visible} of {total} members shown"})
	StrNoMembers     = i18n.MustString("nago.iam.members.no_members", i18n.Values{language.German: "Keine Mitglieder vorhanden.", language.English: "There are no members."})
	StrNoMatch       = i18n.MustString("nago.iam.members.no_match", i18n.Values{language.German: "Keine passenden Mitglieder gefunden.", language.English: "No matching members found."})
	StrNoCandidates  = i18n.MustString("nago.iam.members.no_candidates", i18n.Values{language.German: "Keine Nutzer verfügbar", language.English: "No users available"})
	StrAllAreMembers = i18n.MustString("nago.iam.members.all_are_members", i18n.Values{language.German: "Alle Nutzer sind bereits Mitglied.", language.English: "All users are members already."})
	StrUnknownUser   = i18n.MustString("nago.iam.members.unknown_user", i18n.Values{language.German: "Unbekannter Nutzer", language.English: "Unknown user"})
)

// Options configures an [Editor].
type Options struct {
	// ID distinguishes the states of the editor from those of other editors within the same window. If empty, a
	// default is used, which is fine as long as a window shows a single editor.
	ID string

	// List returns the identifiers of the current members.
	List func() iter.Seq2[user.ID, error]

	// Add makes the given users members. If nil, the editor offers no way to add members.
	Add func(users []user.ID) error

	// Remove removes the given members. If nil, the editor offers no way to remove members.
	Remove func(users []user.ID) error

	// FindByID resolves a member, to show its name, mail address and avatar. See also [Options.WithUsers].
	FindByID func(id user.ID) (option.Opt[user.User], error)

	// FindAll returns all users, of which the picker offers those, who are not yet members. It is only invoked
	// while the picker is shown. See also [Options.WithUsers].
	FindAll func() iter.Seq2[user.User, error]

	// ReadOnly shows the members without any way to add or remove them, e.g. because an external directory
	// manages them. ReadOnlyHint explains why.
	ReadOnly     bool
	ReadOnlyHint string
}

// WithUsers returns a copy of the options, which resolves the users by the given use cases on behalf of the
// subject of the window.
func (o Options) WithUsers(wnd core.Window, users user.UseCases) Options {
	o.FindByID = func(id user.ID) (option.Opt[user.User], error) {
		return users.FindByID(wnd.Subject(), id)
	}

	o.FindAll = func() iter.Seq2[user.User, error] {
		return users.FindAll(wnd.Subject())
	}

	return o
}

type member struct {
	id       user.ID
	name     string
	mail     string
	avatar   image.ID
	selected *core.State[bool]
}

// label names the member like a person would, thus the name is preferred over the mail address.
func (m member) label() string {
	if m.name != "" {
		return m.name
	}

	return m.mail
}

// Editor shows the members with their avatar, name and mail address, together with a quick search and a counter.
// Unless it is read-only, it offers to add users, who are not yet members, by a picker and to remove single or
// selected members. Changes are applied immediately by [Options.Add] and [Options.Remove].
func Editor(wnd core.Window, opts Options) core.View {
	prefix := opts.ID
	if prefix == "" {
		prefix = "nago.iam.members"
	}

	members, err := loadMembers(wnd, opts)
	if err != nil {
		return alert.BannerError(err)
	}

	canAdd := !opts.ReadOnly && opts.Add != nil && opts.FindAll != nil
	canRemove := !opts.ReadOnly && opts.Remove != nil

	search := core.StateOf[string](wnd, prefix+".search")
	predicate := rquery.SimplePredicate[string](search.Get())

	var visible []member
	for _, m := range members {
		if predicate(m.name + " " + m.mail) {
			m.selected = core.StateOf[bool](wnd, prefix+".selected."+string(m.id))
			visible = append(visible, m)
		}
	}

	selectedVisible := func() []member {
		var res []member
		for _, m := range visible {
			if m.selected.Get() {
				res = append(res, m)
			}
		}

		return res
	}

	selectAll := core.StateOf[bool](wnd, prefix+".select-all").Observe(func(newValue bool) {
		for _, m := range visible {
			m.selected.Set(newValue)
		}
	})

	// other members are shown, thus they are not all selected anymore
	search.Observe(func(newValue string) {
		selectAll.Set(false)
	})

	for _, m := range visible {
		m.selected.Observe(func(newValue bool) {
			selectAll.Set(len(selectedVisible()) == len(visible))
		})
	}

	remove := func(ms []member) bool {
		ids := make([]user.ID, 0, len(ms))
		for _, m := range ms {
			ids = append(ids, m.id)
		}

		if err := opts.Remove(ids); err != nil {
			alert.ShowBannerError(wnd, err)
			return false
		}

		// a member who is added again later on must not show up as selected
		for _, m := range ms {
			m.selected.Set(false)
		}

		selectAll.Set(false)
		// the members are no state, thus render again explicitly
		selectAll.Invalidate()
		return true
	}

	selected := selectedVisible()
	removePresented := core.StateOf[bool](wnd, prefix+".remove-presented")
	addPresented := core.StateOf[bool](wnd, prefix+".add-presented")
	// each opening of the picker gets fresh states, because the picker keeps its checkboxes by index and the
	// candidates change with every addition
	addGeneration := core.StateOf[int](wnd, prefix+".add-generation")

	var rows []core.View
	for _, m := range visible {
		entry := list.Entry().
			Headline(m.label()).
			SupportingText(m.mail)

		if m.name == "" {
			entry = entry.SupportingText("")
		}

		if canRemove {
			entry = entry.
				Leading(ui.HStack(
					ui.Checkbox(m.selected.Get()).InputValue(m.selected).ID(m.selected.ID()),
					avatar.TextOrImage(m.label(), m.avatar),
				).Gap(ui.L8)).
				Trailing(ui.TertiaryButton(func() {
					remove([]member{m})
				}).PreIcon(icons.UserRemove).AccessibilityLabel(StrRemoveX.Get(wnd, i18n.String("name", m.label()))))
		} else {
			entry = entry.Leading(avatar.TextOrImage(m.label(), m.avatar))
		}

		rows = append(rows, entry)
	}

	if len(rows) == 0 {
		msg := StrNoMembers.Get(wnd)
		if len(members) > 0 {
			msg = StrNoMatch.Get(wnd)
		}

		rows = append(rows, list.Entry().Headline(msg))
	}

	var counter string
	if len(visible) == len(members) {
		counter = StrXMembers.Get(wnd, float64(len(members)), i18n.Int("amount", len(members)))
	} else {
		counter = StrXOfYMembers.Get(wnd, i18n.Int("visible", len(visible)), i18n.Int("total", len(members)))
	}

	var bulk core.View
	if canRemove {
		if len(selected) > 0 {
			bulk = ui.SecondaryButton(func() {
				removePresented.Set(true)
			}).PreIcon(icons.UserRemove).Title(StrRemoveSelected.Get(wnd, i18n.Int("num", len(selected))))
		} else {
			bulk = ui.SecondaryButton(nil).Enabled(false).Title(StrNoneSelected.Get(wnd))
		}
	}

	memberList := list.List(rows...).
		Footer(ui.Text(counter)).
		FullWidth()

	if canRemove && len(visible) > 0 {
		memberList = memberList.Caption(ui.HStack(
			ui.Checkbox(selectAll.Get()).InputValue(selectAll).ID(selectAll.ID()),
			ui.Text(StrSelectAll.Get(wnd)),
		).Gap(ui.L8))
	}

	added := func() {
		// the members are no state, thus render again explicitly
		selectAll.Invalidate()
	}

	return ui.VStack(
		ui.If(opts.ReadOnly && opts.ReadOnlyHint != "", ui.HStack(
			ui.ImageIcon(icons.InfoCircle),
			ui.Text(opts.ReadOnlyHint),
		).Gap(ui.L8).Alignment(ui.Leading)),

		ui.IfFunc(canRemove && removePresented.Get(), func() core.View {
			return alert.Dialog(
				StrRemoveMembers.Get(wnd),
				ui.Text(StrRemoveMembersDesc.Get(wnd, float64(len(selected)), i18n.Int("amount", len(selected)))),
				removePresented,
				alert.Cancel(nil),
				alert.Confirm(func() (close bool) {
					return remove(selectedVisible())
				}),
			)
		}),

		ui.IfFunc(canAdd && addPresented.Get(), func() core.View {
			return addDialog(wnd, opts, prefix+fmt.Sprintf(".add.%d", addGeneration.Get()), members, addPresented, added)
		}),

		ui.HStack(
			bulk,
			ui.Spacer(),
			ui.ImageIcon(heroSolid.MagnifyingGlass),
			ui.TextField("", search.Get()).
				Style(ui.TextFieldReduced).
				InputValue(search).
				ID(search.ID()),
			ui.If(canAdd, ui.PrimaryButton(func() {
				addGeneration.Set(addGeneration.Get() + 1)
				addPresented.Set(true)
			}).PreIcon(icons.UserAdd).Title(StrAddMembers.Get(wnd))),
		).Gap(ui.L8).FullWidth(),

		memberList,
	).Alignment(ui.Leading).Gap(ui.L8).FullWidth()
}

// addDialog shows the picker of the users, who are not yet members.
func addDialog(wnd core.Window, opts Options, stateID string, members []member, presented *core.State[bool], added func()) core.View {
	isMember := make(map[user.ID]bool, len(members))
	for _, m := range members {
		isMember[m.id] = true
	}

	var candidates []user.User
	for usr, err := range opts.FindAll() {
		if err != nil {
			return alert.Dialog(StrAddMembers.Get(wnd), alert.BannerError(err), presented, alert.Ok())
		}

		if !isMember[usr.ID] {
			candidates = append(candidates, usr)
		}
	}

	if len(candidates) == 0 {
		return alert.Dialog(StrNoCandidates.Get(wnd), ui.Text(StrAllAreMembers.Get(wnd)), presented, alert.Ok())
	}

	slices.SortFunc(candidates, func(a, b user.User) int {
		return xstrings.CompareIgnoreCase(displayName(a), displayName(b))
	})

	toAdd := core.StateOf[[]user.User](wnd, stateID).Observe(func(users []user.User) {
		if len(users) == 0 {
			return
		}

		ids := make([]user.ID, 0, len(users))
		for _, usr := range users {
			ids = append(ids, usr.ID)
		}

		if err := opts.Add(ids); err != nil {
			alert.ShowBannerError(wnd, err)
			return
		}

		added()
	})

	return picker.Picker[user.User](StrAddMembers.Get(wnd), candidates, toAdd).
		Title(StrAddMembers.Get(wnd)).
		// the quick search of the picker filters by this text, thus by name and mail address
		Stringer(func(usr user.User) string {
			return displayName(usr) + " " + string(usr.Email)
		}).
		ItemRenderer2(func(wnd core.Window, usr user.User, state *core.State[bool]) core.View {
			name := displayName(usr)
			return ui.HStack(
				avatar.TextOrImage(name, usr.Contact.Avatar),
				ui.VStack(
					ui.Text(name).LabelFor(state.ID()),
					ui.If(name != string(usr.Email), ui.Text(string(usr.Email)).Font(ui.BodySmall)),
				).Alignment(ui.Leading),
			).Gap(ui.L8).Padding(ui.Padding{}.Vertical(ui.L8))
		}).
		WithDialogPresented(presented).
		MultiSelect(true).
		Dialog()
}

// displayName returns the name of the user or its mail address, if it has no name.
func displayName(usr user.User) string {
	name := strings.TrimSpace(xstrings.Join2(" ", usr.Contact.Firstname, usr.Contact.Lastname))
	if name == "" {
		return string(usr.Email)
	}

	return name
}

func loadMembers(wnd core.Window, opts Options) ([]member, error) {
	var res []member
	seen := map[user.ID]bool{}
	for uid, err := range opts.List() {
		if err != nil {
			return nil, err
		}

		if seen[uid] {
			continue
		}

		seen[uid] = true
		m := member{id: uid}

		var optUsr option.Opt[user.User]
		if opts.FindByID != nil {
			optUsr, err = opts.FindByID(uid)
			if err != nil {
				return nil, err
			}
		}

		if optUsr.IsSome() {
			usr := optUsr.Unwrap()
			m.name = strings.TrimSpace(xstrings.Join2(" ", usr.Contact.Firstname, usr.Contact.Lastname))
			m.mail = string(usr.Email)
			m.avatar = usr.Contact.Avatar
		} else {
			// a stale membership, which still can be removed
			m.name = StrUnknownUser.Get(wnd)
			m.mail = string(uid)
		}

		res = append(res, m)
	}

	slices.SortFunc(res, func(a, b member) int {
		return xstrings.CompareIgnoreCase(a.label(), b.label())
	})

	return res, nil
}
