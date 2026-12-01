// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package dataview

import (
	"fmt"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/localization/rstring"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/accessibility"
	"go.wdy.de/nago/presentation/ui/accordion"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/pager"
)

type FormatHint int

const (
	HintInline FormatHint = iota + 1
	HintInvisible
)

type FieldID string

type CardOptions struct {
	Title FieldID // TitleField identifier (or zero-based index). If empty, the first field is used.
	Hints map[FieldID]FormatHint
}

func (t TDataView[E, ID]) renderCards(ctx core.RenderContext) core.RenderNode {
	wnd := ctx.Window()
	data := t.data

	findAllIDs := t.findAll(t.sortState(wnd))

	var model pager.Model[E, ID]
	if t.model.IsSome() {
		model = t.model.Unwrap()
	} else {
		m, err := pager.NewModel(
			wnd,
			data.FindByID,
			findAllIDs,
			t.modelOptions,
		)

		if err != nil {
			return alert.BannerError(err).Render(ctx)
		}

		model = m
	}

	if model.Window == nil {
		model.Window = wnd
	}

	t.initModel(ctx, model)

	itemIdx := 0
	// the position of an entry counts across all pages, so that screen readers announce e.g. "11 of 57"
	firstPos := model.Page.PageIdx * model.Page.PageSize
	return ui.VStack(
		t.cardActionBar(wnd, model),
	).
		Append(
			t.entriesRegion(wnd, ui.VStack(accessibility.Accessible(ui.VStack(ui.ForEach(model.Page.Items, func(u E) core.View {
				if v := u.Identity(); v == "" {
					panic(fmt.Errorf("an item must not have a zero identity"))
				}

				myState := model.Selections[u.Identity()]
				if myState == nil {
					panic(fmt.Errorf("no selection state for %q", u.Identity()))
				}

				itemIdx++
				fieldIdx := 0

				opts := t.cardOptions
				var titleField Field[E]
				for idx, field := range t.data.Fields {
					if opts.Title == "" {
						if idx == 0 {
							titleField = field
							break
						}
					} else if opts.Title == field.ID {
						titleField = field
						break
					}
				}

				// card
				return accessibility.Accessible(ui.VStack(
					// title
					ui.HStack(
						ui.IfFunc(!t.hideSelection, func() core.View {
							if v := u.Identity(); v == "" {
								panic(fmt.Errorf("an item must not have a zero identity"))
							}

							myState := model.Selections[u.Identity()]
							if myState == nil {
								panic(fmt.Errorf("no selection state for %q", u.Identity()))
							}

							accessibilityLabel := t.selectCheckboxAccessibilityLabel(wnd, myState, u)
							return accessibility.Accessible(ui.Checkbox(myState.Get()).InputValue(myState)).Label(accessibilityLabel)
						}),

						ui.Text(titleField.Name).Font(ui.TitleMedium),
						ui.Spacer(),
						titleField.Map(u),
					).
						Gap(ui.L8).
						FullWidth().
						BackgroundColor(ui.ColorCardTop).
						Padding(ui.Padding{}.All(ui.L16)),
					ui.Space(ui.L4),
				).
					// actual fields
					Append(
						t.cardFields(wnd, u, ui.HStack(
							// field values
							ui.VStack(
								ui.ForEach(t.data.Fields, func(f Field[E]) core.View {

									if f.ID == titleField.ID {
										return nil
									}

									if opts.Hints[f.ID] == HintInvisible {
										return nil
									}

									if f.Visible != nil {
										if !f.Visible(FieldContext{Style: Card, Window: wnd}) {
											return nil
										}
									}

									if opts.Hints[f.ID] == HintInline {
										return ui.HStack(
											ui.Text(f.Name).Font(ui.TitleMedium),
											ui.Spacer(),
											f.Map(u),
										).FullWidth().Padding(ui.Padding{}.Horizontal(ui.L16))
									}

									// the group is named by the field name and its value, so that screen readers announce both together
									fieldIdx++
									nameID := fmt.Sprintf("%s-card-%d-field-%d-name", model.SelectSubset.ID(), itemIdx, fieldIdx)
									valueID := fmt.Sprintf("%s-card-%d-field-%d-value", model.SelectSubset.ID(), itemIdx, fieldIdx)
									return accessibility.Accessible(
										ui.VStack(
											ui.H6(f.Name).Font(ui.TitleMedium).ID(nameID),
											ui.VStack(f.Map(u)).Alignment(ui.Leading).ID(valueID),
										).Alignment(ui.Leading).FullWidth().Padding(ui.Padding{}.Horizontal(ui.L16)),
									).Role(accessibility.RoleGroup).LabelledBy(nameID, valueID)
								})...,
							).Gap(ui.L8).FullWidth(),

							// to right we have an optional chevron
							ui.If(t.addChevronRight, ui.VLine().Frame(ui.Frame{}).Padding(ui.Padding{Left: ui.L16})),
							ui.IfFunc(t.addChevronRight, func() core.View {
								accessibilityLabel := StrInteract.Get(wnd)
								if t.data.AccessibilityLabel != nil {
									accessibilityLabel = StrInteractWithX.Get(wnd, i18n.String("entry", t.data.AccessibilityLabel(u)))
								}
								return ui.VStack(
									ui.TertiaryButton(func() {
										if t.action != nil {
											t.action(u)
										}
									}).
										AccessibilityLabel(accessibilityLabel).
										PreIcon(icons.ChevronRight),
								).Padding(ui.Padding{}.All(ui.L8))
							}),
						).Alignment(ui.Stretch).FullWidth().Key(t.itemKey("item", u.Identity()))),
					).
					Append(ui.Space(ui.L4)).
					FullWidth().
					Gap(ui.L8).
					Border(ui.Border{}.Radius(ui.L16).Width(ui.L1).Color(ui.ColorCardTop))).
					Role(accessibility.RoleListItem).
					Position(firstPos+itemIdx, model.Page.Total)

				/*
					return ui.TableRow(cells...).Action(func() {
						if t.action != nil {
							t.action(u)
						}
					}).HoveredBackgroundColor(ui.ColorCardFooter)*/

			})...).FullWidth().Gap(ui.L16)).Role(accessibility.RoleList)).FullWidth()),
		).
		// page footer
		Append(
			ui.HStack(
				ui.Text(model.PageString()),
				ui.Spacer(),
				pager.Pager(model.PageIdx).Count(model.Page.PageCount).Visible(model.HasPages()),
			).FullWidth(),
		).
		FullWidth().
		Gap(ui.L16).
		Render(ctx)
}

// cardFields makes the fields of a card the action of its entry, if the card has no chevron button, see
// [TDataView.NextActionIndicator]: otherwise, the entry could not be opened at all. With the chevron button, the
// fields have no action, so that a card contains no nested interactive elements.
func (t TDataView[E, ID]) cardFields(wnd core.Window, u E, fields ui.TStack) core.View {
	if t.action == nil || t.addChevronRight {
		return fields
	}

	button := accessibility.Accessible(fields.Action(t.wrappedAction(u))).Role(accessibility.RoleButton)
	if t.data.AccessibilityLabel != nil {
		button = button.Label(StrInteractWithX.Get(wnd, i18n.String("entry", t.data.AccessibilityLabel(u))))
	}

	return button
}

func (t TDataView[E, ID]) cardActionBar(wnd core.Window, model pager.Model[E, ID]) core.View {
	selected := model.Selected()
	dlgSpec := core.StateOf[ConfirmDialog[ID]](wnd, model.SelectSubset.ID()+"-dlgConfirm")
	confirmPresented := core.DerivedState[bool](dlgSpec, "confirm-presented")

	var items []ui.TMenuItem
	for _, selectOption := range t.selectOptions {
		if selectOption.Visible != nil && !selectOption.Visible(selected) {
			continue
		}

		items = append(items,
			ui.MenuItem(func() {
				if selectOption.ConfirmDialog == nil {
					if err := selectOption.Action(selected); err != nil {
						alert.ShowBannerError(wnd, err)
						return
					}

					return
				}

				spec := selectOption.ConfirmDialog(selected)
				spec.action = selectOption.Action
				dlgSpec.Set(spec)
				confirmPresented.Set(true)

			}, ui.HStack(ui.ImageIcon(selectOption.Icon), ui.Text(selectOption.Name).TextAlignment(ui.TextAlignStart)).Gap(ui.L8).Alignment(ui.Leading).FullWidth()).
				AccessibilityLabel(selectOption.Name),
		)
	}

	filterToggle := core.StateOf[bool](wnd, model.SelectSubset.ID()+"-filterToggle")

	sorting := t.sortState(wnd)

	return ui.VStack(
		ui.If(t.actionBarContent != nil, t.actionBarContent),

		ui.HStack(
			t.confirmDialog(wnd, confirmPresented, dlgSpec, selected),

			ui.IfFunc(len(t.selectOptions) > 0 && !t.hideSelection, func() core.View {
				return ui.Menu(
					ui.SecondaryButton(nil).Enabled(len(selected) > 0).PreIcon(icons.Grid).AccessibilityLabel(rstring.LabelOptions.Get(wnd)),
					ui.MenuGroup(items...),
				)
			}),
			ui.If((len(t.selectOptions) > 0 && !t.hideSelection || t.showSearchbar) && t.newAction != nil, ui.VLineWithColor(ui.ColorInputBorder).Frame(ui.Frame{Height: ui.L40})),
			t.newAction,
		).
			FullWidth().
			Gap(ui.L8).
			Alignment(ui.Trailing).
			Padding(ui.Padding{Bottom: ui.L16}),

		ui.HLine().Padding(ui.Padding{}.Vertical(ui.L8)),

		accordion.Accordion(
			ui.HStack(
				accessibility.Accessible(
					ui.ImageIcon(icons.Filter),
				).Hidden(true),
				ui.Text(rstring.LabelFilter.Get(wnd)),
			),
			ui.VStack(
				ui.If(t.showSearchbar, ui.TextField("", model.Query.Get()).Placeholder(fmt.Sprintf("%s…", rstring.ActionSearch.Get(t.wnd))).InputValue(model.Query).Style(ui.TextFieldReduced).Leading(ui.ImageIcon(icons.Search)).FullWidth()),
				ui.HStack(
					accessibility.Accessible(
						ui.TertiaryButton(func() {
							model.UnselectAll()
						}).
							Title(StrXSelected.Get(wnd, i18n.Int("num", model.SelectionCount))).
							PostIcon(icons.Close).Visible(model.SelectionCount > 0),
					).Label(fmt.Sprintf("%s, %s", StrXSelected.Get(wnd, i18n.Int("num", model.SelectionCount)), StrDeselectAll.Get(wnd))),
				).Alignment(ui.Leading).FullWidth(),

				ui.HStack(
					ui.ForEach(t.data.Fields, func(f Field[E]) core.View {
						if !f.sortable() {
							return nil
						}

						// the button carries the label itself, like in the table and the list style
						return ui.SecondaryButton(func() {
							sorting.toggle(f.ID)
						}).Title(f.Name).PreIcon(sorting.icon(f.ID)).AccessibilityLabel(sorting.label(wnd, f.Name, f.ID)).Key("sort", string(f.ID))
					})...,
				).Wrap(true).Gap(ui.L8).FullWidth(),
			).FullWidth().Gap(ui.L8),

			filterToggle,
		).FullWidth(),

		ui.HLine().Padding(ui.Padding{}.Vertical(ui.L8)),
	).FullWidth().Gap(ui.L8).Alignment(ui.Leading)
}
