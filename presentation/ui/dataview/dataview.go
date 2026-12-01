// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package dataview

import (
	"iter"
	"strconv"

	"github.com/worldiety/i18n"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/localization/rstring"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/xslices"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/accessibility"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/pager"
	"golang.org/x/text/language"
)

var (
	StrEntries             = i18n.MustString("nago.dataview.entries", i18n.Values{language.English: "Entries", language.German: "Einträge"})
	StrCreateAccessibility = i18n.MustString("nago.dataview.create_accessibility", i18n.Values{language.English: "Create new entry", language.German: "Neuen Eintrag erstellen"})
	StrDialogDeleteTitle   = i18n.MustString("nago.dataview.dialog.delete_title", i18n.Values{language.English: "Deletes Elements", language.German: "Elemente löschen"})
	StrDialogDeleteDescX   = i18n.MustQuantityString(
		"nago.dataview.dialog.delete_desc",
		i18n.QValues{
			language.English: i18n.Quantities{One: "Delete the selected element?", Other: "Delete {amount} elements?"},
			language.German:  i18n.Quantities{One: "Soll das ausgewählte Element unwiderruflich gelöscht werden?", Other: "Sollen {amount} Elemente unwiderruflich gelöscht werden?"},
		},
	)
)

type Style int

const (
	Auto Style = iota
	Table
	Card
	List
)

type ConfirmDialog[ID any] struct {
	Title   string
	Message string
	action  func(selected []ID) error // func of SelectOption.Action
}

type SelectOption[ID any] struct {
	Icon          core.SVG
	Name          string
	Action        func(selected []ID) error
	Visible       func(selected []ID) bool
	ConfirmDialog func(selected []ID) ConfirmDialog[ID]
}

type CreateOption struct {
	Icon    core.SVG
	Name    string
	Action  func() error
	Visible func() bool
}

// NewSelectOptionDelete is a factory to create a generic delete option with a standard confirm dialog.
func NewSelectOptionDelete[ID any](wnd core.Window, action func(selected []ID) error) SelectOption[ID] {
	return SelectOption[ID]{
		Icon:   icons.TrashBin,
		Name:   StrDialogDeleteTitle.Get(wnd),
		Action: action,
		ConfirmDialog: func(selected []ID) ConfirmDialog[ID] {
			return ConfirmDialog[ID]{
				Title:   rstring.ActionDelete.Get(wnd),
				Message: StrDialogDeleteDescX.Get(wnd, float64(len(selected)), i18n.Int("amount", len(selected))),
			}
		},
	}
}

type Data[E data.Aggregate[ID], ID ~string] struct {
	FindAll            iter.Seq2[ID, error]
	FindByID           data.ByIDFinder[E, ID]
	Fields             []Field[E]
	ID                 string
	AccessibilityLabel func(obj E) string
}

type FieldContext struct {
	Window core.Window
	Style  Style
}

type Field[E any] struct {
	ID FieldID // ID may is optional and may be empty. You can set this to apply other effects like default enabled sorting.

	Name string
	Map  func(obj E) core.View

	// Comparator may be nil to disable field sorting. If not-nil this will increase at least the temporary
	// amount of memory to O(n) to apply the comparator on the entire data set. If you can provide a natural
	// identifier order which would be fine for most use cases, you should definitely rely on it for performance.
	// The comparator defines the ascending order, the descending order negates it. A field without a Name
	// gets no sort control.
	Comparator func(a, b E) int

	// Empty optionally reports whether obj has no value in this field. When sorting by this field, such entries
	// are kept at the end in both directions and the Comparator is never applied to them.
	Empty func(obj E) bool

	// Visible is an optional predicate which determines if this field shall be generally shown or not.
	Visible func(ctx FieldContext) bool
}

// compare returns the comparator of the field for the given direction, which keeps the empty entries at the end.
func (f Field[E]) compare(reverse bool) func(a, b E) int {
	return func(a, b E) int {
		if f.Empty != nil {
			ea, eb := f.Empty(a), f.Empty(b)
			switch {
			case ea && eb:
				return 0
			case ea:
				return 1
			case eb:
				return -1
			}
		}

		if reverse {
			return -f.Comparator(a, b)
		}

		return f.Comparator(a, b)
	}
}

// sortable tells whether the field gets a sort control.
func (f Field[E]) sortable() bool {
	return f.Comparator != nil && f.Name != ""
}

func MinSizeMedium() func(ctx FieldContext) bool {
	return func(ctx FieldContext) bool {
		return ctx.Window.Info().SizeClass >= core.SizeClassMedium
	}
}

func MinSizeLarge() func(ctx FieldContext) bool {
	return func(ctx FieldContext) bool {
		return ctx.Window.Info().SizeClass >= core.SizeClassLarge
	}
}

func MinSizeXL() func(ctx FieldContext) bool {
	return func(ctx FieldContext) bool {
		return ctx.Window.Info().SizeClass >= core.SizeClassXL
	}
}

func MinSize2XL() func(ctx FieldContext) bool {
	return func(ctx FieldContext) bool {
		return ctx.Window.Info().SizeClass >= core.SizeClass2XL
	}
}

type TDataView[E data.Aggregate[ID], ID ~string] struct {
	data             Data[E, ID]
	action           func(e E)
	newAction        core.View
	selectOptions    []SelectOption[ID]
	modelOptions     pager.ModelOptions
	model            option.Opt[pager.Model[E, ID]]
	hideSelection    bool
	actionBarContent core.View
	showSearchbar    bool
	addChevronRight  bool
	wnd              core.Window
	style            Style
	cardOptions      CardOptions
	tableOptions     TableOptions
	listOptions      ListOptions[ID]
	createMenuGroup  *ui.TMenuGroup
	selectionChanged func([]ID)
	entriesLabel     string
	// positional is set, if the identities are positions within a slice rather than stable ids, see FromSlice.
	// Such an identity must not serve as key of a callback, see [core.MountKeyedCallback].
	positional bool
}

type Idx string

func (i Idx) Int() (int, bool) {
	v, err := strconv.Atoi(string(i))
	return v, err == nil
}

type Element[T any] struct {
	ID    Idx
	Index int
	Value T
}

func (e Element[T]) Identity() Idx {
	return e.ID
}

// FromSlice takes the given slice of T and wraps it into an index Element box, so that the identity
// is based on the index within the slice. This works for any kind of T.
func FromSlice[T any](wnd core.Window, slice []T, fields []Field[Element[T]]) TDataView[Element[T], Idx] {
	idents := make([]Idx, 0, len(slice))
	for i := range slice {
		idents = append(idents, Idx(strconv.Itoa(i)))
	}

	t := FromData[Element[T], Idx](wnd, Data[Element[T], Idx]{
		FindAll: xslices.ValuesWithError(idents, nil),
		FindByID: func(id Idx) (option.Opt[Element[T]], error) {
			i, err := strconv.Atoi(string(id))
			if err != nil {
				return option.Opt[Element[T]]{}, err
			}

			return option.Some(Element[T]{
				ID:    id,
				Index: i,
				Value: slice[i],
			}), nil
		},
		Fields: fields,
	})
	t.positional = true

	return t
}

// itemKey returns the key of a callback which acts on the item with the given identity, see
// [core.MountKeyedCallback]. It is empty for positional identities, which would name a position instead.
func (t TDataView[E, ID]) itemKey(name string, id ID) (string, string) {
	if t.positional {
		return "", ""
	}

	return name, string(id)
}

func FromData[E data.Aggregate[ID], ID ~string](wnd core.Window, data Data[E, ID]) TDataView[E, ID] {
	t := TDataView[E, ID]{
		data: data,
		wnd:  wnd,
	}

	t.modelOptions.StatePrefix = data.ID

	initView(&t)
	return t
}

func FromModel[E data.Aggregate[ID], ID ~string](wnd core.Window, model pager.Model[E, ID], fields []Field[E]) TDataView[E, ID] {
	t := TDataView[E, ID]{
		model: option.Some(model),
		wnd:   wnd,
		data: Data[E, ID]{
			Fields: fields,
		},
	}

	initView(&t)
	return t
}

func initView[E data.Aggregate[ID], ID ~string](t *TDataView[E, ID]) {
	for i, field := range t.data.Fields {
		if field.ID == "" {
			t.data.Fields[i].ID = FieldID(strconv.Itoa(i))
		}
	}
}

// Action sets a global listener which is triggered, if an entry has been clicked.
// This automatically sets [TDataView.NextActionIndicator] to true.
func (t TDataView[E, ID]) Action(fn func(e E)) TDataView[E, ID] {
	t.action = fn
	t.addChevronRight = true
	return t
}

// NextActionIndicator sets a flag if another column should be appended to indicate
// that an entry has an attached next-action. In the card style, the indicator is a button and
// the only control of the action; without it, the fields of a card trigger the action. Table
// rows and list entries trigger the action either way.
// Deactivating this despite having an action is bad practice and bad for accessibility.
func (t TDataView[E, ID]) NextActionIndicator(b bool) TDataView[E, ID] {
	t.addChevronRight = b
	return t
}

// CreateAction is a conventional default factory to create a new element for this data view. It has a default
// position, icon, text and button style. See also [TDataView.CreateActionView] and [TDataView.CreateOptions].
func (t TDataView[E, ID]) CreateAction(fn func()) TDataView[E, ID] {
	return t.CreateActionWithLabel(fn, rstring.ActionNew.Get(t.wnd), StrCreateAccessibility.Get(t.wnd))
}

// CreateActionWithLabel is like CreateAction, but with a custom button label
func (t TDataView[E, ID]) CreateActionWithLabel(fn func(), label, accessibilityLabel string) TDataView[E, ID] {
	return t.CreateActionView(ui.PrimaryButton(fn).PreIcon(icons.Plus).Title(label).AccessibilityLabel(accessibilityLabel))
}

// CreateOptions is default factory for [TDataView.NewActionView]. See also [TDataView.NewAction].
// It inserts a popup menu on the conventional new-button and offers all the defined options.
func (t TDataView[E, ID]) CreateOptions(actions ...CreateOption) TDataView[E, ID] {
	if len(actions) == 0 {
		return t
	}

	var items []ui.TMenuItem
	for _, action := range actions {
		if action.Visible == nil || action.Visible() {
			items = append(items,
				ui.MenuItem(
					func() {
						if err := action.Action; err != nil {
							alert.ShowBannerError(t.wnd, err())
							return
						}
					},
					ui.HStack(ui.ImageIcon(action.Icon), ui.Text(action.Name).TextAlignment(ui.TextAlignStart)).Gap(ui.L8).Alignment(ui.Leading).FullWidth()).
					AccessibilityLabel(action.Name),
			)
		}
	}

	t.createMenuGroup = new(ui.MenuGroup(items...))
	return t.CreateActionView(
		ui.Menu(
			ui.PrimaryButton(nil).PreIcon(icons.Plus).Title(rstring.ActionNew.Get(t.wnd)),
			*t.createMenuGroup,
		),
	)
}

// CreateActionView inserts the given view to idiomatic position for creating new elements.
// See also [TDataView.CreateAction] or [TDataView.CreateOptions] for factories to bootstrap common situations.
// Note that this is ignored when used in with style [List]. Use CreateOptions instead.
func (t TDataView[E, ID]) CreateActionView(view core.View) TDataView[E, ID] {
	t.newAction = view
	return t
}

// Selection enabled the flag to show or hide data selection. Default is show selection.
// See also [TDataView.SelectOptions].
func (t TDataView[E, ID]) Selection(showSelection bool) TDataView[E, ID] {
	t.hideSelection = !showSelection
	return t
}

func (t TDataView[E, ID]) Style(style Style) TDataView[E, ID] {
	t.style = style
	return t
}

func (t TDataView[E, ID]) CardOptions(cardOptions CardOptions) TDataView[E, ID] {
	t.cardOptions = cardOptions
	return t
}

func (t TDataView[E, ID]) ListOptions(listOptions ListOptions[ID]) TDataView[E, ID] {
	t.listOptions = listOptions
	return t
}

func (t TDataView[E, ID]) TableOptions(tableOptions TableOptions) TDataView[E, ID] {
	t.tableOptions = tableOptions
	return t
}

// SelectOptions adds a default options button, which is enabled if at least a single item is selected.
// See also [NewSelectOptionDelete].
func (t TDataView[E, ID]) SelectOptions(options ...SelectOption[ID]) TDataView[E, ID] {
	t.selectOptions = options
	return t
}

// SelectionChanged sets a callback which is triggered when the selection of this data view has changed.
// It returns the IDs of the currently selected items.
func (t TDataView[E, ID]) SelectionChanged(fn func([]ID)) TDataView[E, ID] {
	t.selectionChanged = fn
	return t
}

// ModelOptions sets the internal model options used to render directly.
func (t TDataView[E, ID]) ModelOptions(opts pager.ModelOptions) TDataView[E, ID] {
	t.modelOptions = opts
	return t
}

// ActionBarContent allows the user to set some custom content to be shown in the action bar e.g., a short description.
func (t TDataView[E, ID]) ActionBarContent(content core.View) TDataView[E, ID] {
	t.actionBarContent = content
	return t
}

// EntriesLabel sets the accessible name of the landmark region, which contains the entries of the current page.
// Screen reader users can use it to jump directly to the first entry, e.g. after switching the page. The region
// exists in all styles. If label is empty, the default name "Entries" is used.
func (t TDataView[E, ID]) EntriesLabel(label string) TDataView[E, ID] {
	t.entriesLabel = label
	return t
}

func (t TDataView[E, ID]) Search(visible bool) TDataView[E, ID] {
	t.showSearchbar = visible
	return t
}

func (t TDataView[E, ID]) Render(ctx core.RenderContext) core.RenderNode {
	var style Style
	if t.style == Auto {
		if len(t.data.Fields) < 2 {
			style = Table
		} else {
			if ctx.Window().Info().SizeClass <= core.SizeClassSmall {
				style = Card
			}
		}

	} else {
		style = t.style
	}

	switch style {
	case Card:
		return t.renderCards(ctx)
	case List:
		return t.renderList(ctx)
	default:
		return t.renderTable(ctx)
	}

}

func (t TDataView[E, ID]) confirmDialog(wnd core.Window, presented *core.State[bool], spec *core.State[ConfirmDialog[ID]], selected []ID) core.View {
	if !presented.Get() {
		return nil
	}

	return alert.Dialog(spec.Get().Title, ui.Text(spec.Get().Message), presented, alert.Closeable(), alert.Cancel(nil), alert.Confirm(func() (close bool) {
		if err := spec.Get().action(selected); err != nil {
			alert.ShowBannerError(wnd, err)
			return false
		}

		return true
	}))
}

func (t TDataView[E, ID]) wrappedAction(e E) func() {
	if t.action == nil {
		return nil
	}

	return func() {
		t.action(e)
	}
}

func (t TDataView[E, ID]) initModel(ctx core.RenderContext, model pager.Model[E, ID]) {
	if fn := t.selectionChanged; fn != nil {
		fn(model.Selected())
	}
}

// entriesLabelOrDefault returns the accessible name of the entries region, see [TDataView.EntriesLabel].
func (t TDataView[E, ID]) entriesLabelOrDefault(wnd core.Window) string {
	if t.entriesLabel != "" {
		return t.entriesLabel
	}

	return StrEntries.Get(wnd)
}

// entriesRegion marks the entries of the current page as a named landmark region, so that screen reader users
// can jump directly to the start of the entries, e.g. after switching the page using the pager.
func (t TDataView[E, ID]) entriesRegion(wnd core.Window, content ui.TVStack) core.View {
	return accessibility.Accessible(content).Role(accessibility.RoleRegion).Label(t.entriesLabelOrDefault(wnd))
}

func (t TDataView[E, ID]) selectCheckboxAccessibilityLabel(wnd core.Window, selected *core.State[bool], u E) string {
	if t.data.AccessibilityLabel == nil {
		if selected.Get() {
			return StrDeselect.Get(wnd)
		}
		return StrSelect.Get(wnd)
	} else {
		if selected.Get() {
			return StrDeselectX.Get(wnd, i18n.String("x", t.data.AccessibilityLabel(u)))
		}
		return StrSelectX.Get(wnd, i18n.String("entry", t.data.AccessibilityLabel(u)))
	}
}
