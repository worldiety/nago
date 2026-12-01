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
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/pager"
	"golang.org/x/text/language"
)

var (
	StrSearch        = i18n.MustString("nago.dataview.search", i18n.Values{language.English: "Search entries", language.German: "Einträge durchsuchen"})
	StrActions       = i18n.MustString("nago.dataview.actions", i18n.Values{language.English: "Actions", language.German: "Aktionen"})
	StrXSelected     = i18n.MustVarString("nago.dataview.x_selected", i18n.Values{language.English: "{num} selected", language.German: "{num} ausgewählt"})
	StrDeselectX     = i18n.MustVarString("nago.dataview.deselect_x", i18n.Values{language.English: "Deselect {x}", language.German: "{x} abwählen"})
	StrDeselect      = i18n.MustString("nago.dataview.deselect", i18n.Values{language.English: "Deselect", language.German: "Abwählen"})
	StrDeselectAll   = i18n.MustString("nago.dataview.deselect_all", i18n.Values{language.English: "Deselect all", language.German: "Alle abwählen"})
	StrSelect        = i18n.MustString("nago.dataview.select", i18n.Values{language.English: "Select", language.German: "Auswählen"})
	StrSelectX       = i18n.MustVarString("nago.dataview.select_x", i18n.Values{language.English: "Select {entry}", language.German: "{entry} auswählen"})
	StrSelectAll     = i18n.MustString("nago.dataview.select_all", i18n.Values{language.English: "Select all", language.German: "Alle auswählen"})
	StrInteract      = i18n.MustString("nago.dataview.interact", i18n.Values{language.English: "Interact with entry", language.German: "Mit Eintrag interagieren"})
	StrInteractWithX = i18n.MustVarString("nago.dataview.interact_with_x", i18n.Values{language.English: "Interact with {entry}", language.German: "Mit {entry} interagieren"})
)

type TableOptions struct {
	ColumnWidths map[FieldID]ui.Length // Field ID -> column width

	// MinWidth is the optional minimum width of the table. If set, only the table scrolls horizontally, if it is
	// wider than the view, while the action bar above and the pager below keep the width of the view.
	MinWidth ui.Length
}

func (t TDataView[E, ID]) renderTable(ctx core.RenderContext) core.RenderNode {
	wnd := ctx.Window()
	data := t.data

	sorting := t.sortState(wnd)
	findAllIDs := t.findAll(sorting)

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

	var cols []ui.TTableColumn
	if !t.hideSelection {
		cols = append(cols, ui.TableColumn(
			accessibility.Accessible(
				ui.Checkbox(model.SelectSubset.Get()).InputChecked(model.SelectSubset),
			).Label(StrSelectAll.Get(wnd)),
		).AccessibilityLabel(StrSelect.Get(wnd)).Width(ui.L64))
	}

	for _, field := range data.Fields {
		if field.Visible != nil {
			if !field.Visible(FieldContext{Style: Table, Window: wnd}) {
				continue
			}
		}

		if !field.sortable() {
			cols = append(cols, ui.TableColumn(ui.Text(field.Name)).Width(t.tableOptions.ColumnWidths[field.ID]))
			continue
		}

		cols = append(cols, ui.TableColumn(ui.HStack(
			ui.Text(field.Name),
			ui.TertiaryButton(func() {
				sorting.toggle(field.ID)
			}).PreIcon(sorting.icon(field.ID)).AccessibilityLabel(sorting.label(wnd, field.Name, field.ID)).Key("sort", string(field.ID)),
		)).Width(t.tableOptions.ColumnWidths[field.ID]))
	}

	if t.addChevronRight {
		cols = append(cols, ui.TableColumn(ui.Text("")).Width(ui.L64).AccessibilityLabel(StrActions.Get(wnd)))
	}

	// the header is row 1 and the rows count across all pages, so that screen readers announce e.g. "row 12 of 58"
	rowIdx := model.Page.PageIdx*model.Page.PageSize + 1
	table := ui.Table(cols...).Rows(
		ui.ForEach(model.Page.Items, func(u E) ui.TTableRow {
			rowIdx++
			if v := u.Identity(); v == "" {
				//panic(fmt.Errorf("an item must not have a zero identity"))
				return ui.TableRow(ui.TableCell(ui.Text("invalid item: zero identity"))).BackgroundColor(ui.ColorSemanticError).RowIndex(rowIdx)
			}

			myState := model.Selections[u.Identity()]
			if myState == nil {
				panic(fmt.Errorf("no selection state for %q", u.Identity()))
			}

			var cells []ui.TTableCell
			if !t.hideSelection {
				accessibilityLabel := t.selectCheckboxAccessibilityLabel(wnd, myState, u)
				cells = append(cells, ui.TableCell(accessibility.Accessible(ui.Checkbox(myState.Get()).InputChecked(myState)).Label(accessibilityLabel)))
			}
			for _, field := range data.Fields {
				if field.Visible != nil {
					if !field.Visible(FieldContext{Style: Table, Window: wnd}) {
						continue
					}
				}
				cells = append(cells, ui.TableCell(field.Map(u)))
			}

			if t.addChevronRight {
				accessibilityLabel := StrInteract.Get(wnd)
				if t.data.AccessibilityLabel != nil {
					accessibilityLabel = StrInteractWithX.Get(wnd, i18n.String("entry", t.data.AccessibilityLabel(u)))
				}
				cells = append(cells, ui.TableCell(
					ui.TertiaryButton(func() {
						if t.action != nil {
							t.action(u)
						}
					}).
						AccessibilityLabel(accessibilityLabel).
						PreIcon(icons.ChevronRight),
				).Alignment(ui.Trailing))
			}

			return ui.TableRow(cells...).Key(t.itemKey("row", u.Identity())).Action(t.wrappedAction(u)).HoveredBackgroundColor(ui.ColorCardFooter).RowIndex(rowIdx)
		})...,
	)

	footer := ui.HStack(
		ui.Text(model.PageString()),
		ui.Spacer(),
		pager.Pager(model.PageIdx).Count(model.Page.PageCount).Visible(model.HasPages()),
	).FullWidth()

	if t.tableOptions.MinWidth == "" {
		// the footer is the last row after the header and all entries
		footerRowIdx := model.Page.Total + 2
		return ui.VStack(
			t.tableActionBar(wnd, model),
			t.entriesRegion(wnd, ui.VStack(
				table.Rows(
					ui.TableRow(ui.TableCell(footer).ColSpan(len(cols))).BackgroundColor(ui.ColorCardFooter).RowIndex(footerRowIdx),
				).RowCount(footerRowIdx).Frame(ui.Frame{}.FullWidth()),
			).FullWidth()),
		).FullWidth().Render(ctx)
	}

	// only the table scrolls horizontally, the action bar and the footer keep the width of the view
	return ui.VStack(
		t.tableActionBar(wnd, model),
		t.entriesRegion(wnd, ui.VStack(
			ui.ScrollView(
				table.RowCount(model.Page.Total+1).Border(ui.Border{}).Frame(ui.Frame{MinWidth: t.tableOptions.MinWidth, Width: ui.Full}),
			).Axis(ui.ScrollViewAxisHorizontal).Border(ui.Border{}.TopRadius(ui.L20)).FullWidth(),
			footer.
				BackgroundColor(ui.ColorCardFooter).
				Padding(ui.Padding{}.Horizontal(ui.L24).Vertical(ui.L16)).
				Border(ui.Border{TopWidth: ui.L1, TopColor: ui.M5}.BottomRadius(ui.L20)),
		).FullWidth()),
	).FullWidth().Render(ctx)
}

func (t TDataView[E, ID]) tableActionBar(wnd core.Window, model pager.Model[E, ID]) core.View {
	if wnd.Info().SizeClass <= core.SizeClassSmall {
		return t.cardActionBar(wnd, model)
	}

	selected := model.Selected()
	dlgSpec := core.StateOf[ConfirmDialog[ID]](wnd, model.SelectSubset.ID()+"-dlgConfirm")
	confirmPresented := core.DerivedState[bool](dlgSpec, "confirm-presented")

	var items []ui.TMenuItem
	for _, selectOption := range t.selectOptions {

		if selectOption.Visible != nil && !selectOption.Visible(selected) {
			continue
		}

		items = append(items, ui.MenuItem(func() {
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

		}, ui.HStack(ui.ImageIcon(selectOption.Icon), ui.Text(selectOption.Name).TextAlignment(ui.TextAlignStart)).Gap(ui.L8).Alignment(ui.Leading).FullWidth()))
	}

	return ui.HStack(
		t.confirmDialog(wnd, confirmPresented, dlgSpec, selected),

		ui.If(t.actionBarContent != nil, t.actionBarContent),

		ui.Spacer(),

		ui.If(t.showSearchbar,
			ui.TextField("", model.Query.Get()).
				Placeholder(fmt.Sprintf("%s…", rstring.ActionSearch.Get(t.wnd))).
				InputValue(model.Query).
				Style(ui.TextFieldReduced).
				Leading(ui.ImageIcon(icons.Search)).
				AccessibilityLabel(StrSearch.Get(wnd)),
		),

		ui.TertiaryButton(func() {
			model.UnselectAll()
		}).
			Title(StrXSelected.Get(wnd, i18n.Int("num", model.SelectionCount))).
			AccessibilityLabel(fmt.Sprintf("%s, %s", StrXSelected.Get(wnd, i18n.Int("num", model.SelectionCount)), StrDeselectAll.Get(wnd))).
			PostIcon(icons.Close).
			Visible(model.SelectionCount > 0),

		ui.IfFunc(len(t.selectOptions) > 0 && !t.hideSelection, func() core.View {
			if len(selected) == 0 {
				return ui.SecondaryButton(nil).Enabled(false).Title(rstring.LabelOptions.Get(wnd)).PreIcon(icons.Grid)
			}

			return ui.Menu(
				ui.SecondaryButton(nil).Title(rstring.LabelOptions.Get(wnd)).PreIcon(icons.Grid),
				ui.MenuGroup(items...),
			)
		}),
		ui.If((len(t.selectOptions) > 0 && !t.hideSelection || t.showSearchbar) && t.newAction != nil, ui.VLineWithColor(ui.ColorInputBorder).Frame(ui.Frame{Height: ui.L40})),
		t.newAction,
	).
		FullWidth().
		Gap(ui.L8).
		Padding(ui.Padding{Bottom: ui.L16})
}
