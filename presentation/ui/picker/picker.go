// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package picker

import (
	"fmt"
	"iter"
	"log/slog"
	"math/rand"
	"reflect"
	"regexp"
	"strings"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/data/rquery"
	"go.wdy.de/nago/presentation/core"
	heroSolid "go.wdy.de/nago/presentation/icons/hero/solid"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/accessibility"
	"go.wdy.de/nago/presentation/ui/alert"
)

type Data[E data.Aggregate[ID], ID ~string] struct {
	FindAll  iter.Seq2[ID, error]
	FindByID data.ByIDFinder[E, ID]
	Stringer func(E) string
	ID       string
}

// TPicker is a composite component (Picker).
// It displays a list of values and lets users choose one or multiple items,
// with optional "Select all" and quick-filtering support. Rendering of both the
// selected summary and the selectable rows is customizable via callbacks.
// The picker can bind to external selection state or manage its own, and it
// can be presented in a dialog with configurable options.
type TPicker[T any] struct {
	id                   string                          // random id with a letter prefix, so that it is usable as a css selector
	name                 string                          // name of the picker, like a input name
	renderPicked         func(TPicker[T], []T) core.View // renders the "picked" summary view from current selections
	renderToSelect2      func(wnd core.Window, self TPicker[T], item T, state *core.State[bool]) core.View
	stringer             func(T) string      // returns a textual representation (used e.g. for quick search/filter)
	label                string              // primary label shown with the control
	supportingText       string              // secondary/helper text shown under the label
	errorText            string              // validation or error message
	values               []T                 // full set of candidate values to pick from
	frame                ui.Frame            // layout container / sizing and spacing context
	title                string              // title used when the picker is presented (e.g., in a dialog)
	selectAllCheckbox    *core.State[bool]   // nil if "Select all" is not applicable/enabled
	targetSelectedState  *core.State[[]T]    // external binding; nil if uncontrolled
	currentSelectedState *core.State[[]T]    // internal working selection (mirrors/buffers target state during edits)
	pickerPresented      *core.State[bool]   // controls whether the picker UI is currently shown
	multiselect          *core.State[bool]   // true for multi-select mode; single-select otherwise
	checkboxStates       []*core.State[bool] // per-item selection states (used in multi-select list)
	quickSearch          *core.State[string] // current quick-filter query; nil if filtering is disabled
	selectAllSupported   bool                // enables/disables "Select all" behavior
	quickFilterSupported bool                // enables/disables quick search/filter UI
	disabled             bool                // when true, interaction is disabled
	detailView           core.View           // optional detail pane shown alongside the list
	invisible            bool                // when true, the control is not rendered
	dlgOptions           []alert.Option      // dialog options used when presenting the picker
}

// FromData is similar to the dataview package. However, the picker is used in the dataview package itself
// and therefore we cannot depend on it without an import cycle. The current implementation does not yet
// benefit from the potential performance improvements and instead wrap the legacy api which will switch in the
// future.
func FromData[E data.Aggregate[ID], ID ~string](label string, selectedState *core.State[[]E], data Data[E, ID]) TPicker[E] {
	var tmp []E
	for id, err := range data.FindAll {
		if err != nil {
			slog.Error("failed to find all items", "err", err.Error())
			continue
		}

		optE, err := data.FindByID(id)
		if err != nil {
			slog.Error("failed to find by id", "err", err.Error())
			continue
		}

		if optE.IsNone() {
			continue
		}

		tmp = append(tmp, optE.Unwrap())
	}

	return Picker[E](label, tmp, selectedState).Stringer(data.Stringer)
}

// Picker takes the given slice and state to represent the selection. Internally, it uses deep equals, to determine
// the unique set of selected elements and coordinate that with the UI state.
func Picker[T any](label string, values []T, selectedState *core.State[[]T]) TPicker[T] {
	c := TPicker[T]{
		// keep the id stable across render cycles, otherwise the focus cannot return to the picker after closing
		// the dialog and labels lose their input reference
		id: core.DerivedState[string](selectedState, ".pck.id").Init(func() string {
			return fmt.Sprintf("picker%d", rand.Intn(999999999999))
		}).Get(),
		selectAllCheckbox: core.DerivedState[bool](selectedState, "pck.all"),
		multiselect:       core.DerivedState[bool](selectedState, ".pck.ms"),
		// warning: do not reference this from constructor, because it may get overridden from outside
		pickerPresented:      core.DerivedState[bool](selectedState, ".pck.pre"),
		quickSearch:          core.DerivedState[string](selectedState, ".pck.qs"),
		label:                label,
		values:               values,
		targetSelectedState:  selectedState,
		currentSelectedState: core.DerivedState[[]T](selectedState, ".pck.tmp"),
		selectAllSupported:   true,
		quickFilterSupported: true,
		checkboxStates:       make([]*core.State[bool], 0, len(values)),
	}

	c = c.ItemRenderer(nil)

	c.stringer = func(t T) string {
		return fmt.Sprintf("%v", t)
	}

	for i := range c.values {
		c.checkboxStates = append(c.checkboxStates, core.DerivedState[bool](selectedState, fmt.Sprintf(".pck.cb-%d", i)).
			Observe(func(newValue bool) {
				if !c.multiselect.Get() {
					for i2, state := range c.checkboxStates {
						if i2 != i {
							state.Set(false)
						}
					}
				}

				count := c.syncCurrentSelectedState()

				c.selectAllCheckbox.Set(count == len(c.values))
			}))
	}

	c.selectAllCheckbox.Observe(func(newValue bool) {
		for _, state := range c.checkboxStates {
			state.Set(newValue)
		}

		if !newValue {
			c.currentSelectedState.Set(nil)
		} else {
			c.currentSelectedState.Set(append([]T{}, c.values...))
		}
	})

	// init the checkbox state exactly once
	c.selectAllCheckbox.Init(func() bool {
		c.syncCheckboxStates(c.targetSelectedState)
		return false
	})

	if c.currentSelectedState.Get() == nil {
		// try to optimize state init to lower roundtrip times. we cannot use init, because
		// of logic ordering
		count := c.syncCurrentSelectedState()
		c.selectAllCheckbox.Set(count == len(c.values))
	}

	return c
}

// Name sets the picker's name, just like you would set the name of a text input
func (c TPicker[T]) Name(name string) TPicker[T] {
	c.name = name
	return c
}

func (c TPicker[T]) Stringer(stringer func(T) string) TPicker[T] {
	c.stringer = stringer
	return c
}

func (c TPicker[T]) syncCurrentSelectedState() (selectedCount int) {
	// better re-allocate, we don't know what the owner does with it and it may break value-semantics otherwise
	selected := make([]T, 0, len(c.values))
	count := 0
	for i2, state := range c.checkboxStates {
		if state.Get() {
			selected = append(selected, c.values[i2])
			count++
		}
	}
	c.currentSelectedState.Set(selected)

	return count
}

func (c TPicker[T]) DialogPresented() *core.State[bool] {
	return c.pickerPresented
}

func (c TPicker[T]) WithDialogPresented(state *core.State[bool]) TPicker[T] {
	c.pickerPresented = state
	return c
}

func (c TPicker[T]) syncCheckboxStates(state *core.State[[]T]) {
	for i, value := range c.values {
		found := false
		equalable, ok := any(value).(interface{ Equals(other any) bool })
		for _, t := range state.Get() {
			if ok {
				if equalable.Equals(t) {
					found = true
					break
				}

			} else {
				if reflect.DeepEqual(value, t) {
					found = true
					break
				}
			}

		}

		c.checkboxStates[i].Set(found)
	}

}

// DetailView is optional and placed between the picker section and the button footer.
func (c TPicker[T]) DetailView(detailView core.View) TPicker[T] {
	c.detailView = detailView
	return c
}

func (c TPicker[T]) Padding(padding ui.Padding) ui.DecoredView {
	//TODO implement me
	return c
}

func (c TPicker[T]) Frame(frame ui.Frame) ui.DecoredView {
	c.frame = frame
	return c
}

func (c TPicker[T]) FullWidth() TPicker[T] {
	c.frame = c.frame.FullWidth()
	return c
}

func (c TPicker[T]) WithFrame(fn func(ui.Frame) ui.Frame) ui.DecoredView {
	c.frame = fn(c.frame)
	return c
}

func (c TPicker[T]) Border(border ui.Border) ui.DecoredView {
	//TODO implement me
	return c
}

func (c TPicker[T]) Visible(visible bool) ui.DecoredView {
	c.invisible = !visible
	return c
}

func (c TPicker[T]) AccessibilityLabel(label string) ui.DecoredView {
	//TODO implement me
	return c
}

func (c TPicker[T]) Title(title string) TPicker[T] {
	c.title = title
	return c
}

func (c TPicker[T]) SupportingText(text string) TPicker[T] {
	c.supportingText = text
	return c
}

func (c TPicker[T]) ErrorText(text string) TPicker[T] {
	c.errorText = text
	return c
}

// MultiSelect is by default false.
func (c TPicker[T]) MultiSelect(mv bool) TPicker[T] {
	c.multiselect.Set(mv)
	return c
}

// SelectAllSupported sets the select-all-support and if true and
// multiSelect is enabled, a checkbox to select all is shown. Default is true.
func (c TPicker[T]) SelectAllSupported(flag bool) TPicker[T] {
	c.selectAllSupported = flag
	return c
}

// QuickFilterSupported sets the quick-filter-support and if true and
// values contains more than 10 items, the quick filter is shown. Default is true.
func (c TPicker[T]) QuickFilterSupported(flag bool) TPicker[T] {
	c.quickFilterSupported = flag
	return c
}

// ItemPickedRenderer can be customized to return a non-text view for the given T. This is shown
// within the selected window for the currently selected items.
func (c TPicker[T]) ItemPickedRenderer(fn func([]T) core.View) TPicker[T] {
	c.renderPicked = func(t TPicker[T], ts []T) core.View {
		return fn(ts)
	}
	return c
}

// Deprecated: use ItemRenderer2
// ItemRenderer can be customized to return a non-text view for the given T. This is
// shown within the picker popup. If fn is nil, the default fallback rendering will be applied.
func (c TPicker[T]) ItemRenderer(fn func(T) core.View) TPicker[T] {
	if fn == nil {
		return c.ItemRenderer2(nil)
	}

	return c.ItemRenderer2(func(wnd core.Window, item T, state *core.State[bool]) core.View {
		return fn(item)
	})
}

// ItemRenderer2 can be customized to return a non-text view for the given T. This is
// shown within the picker popup. If fn is nil, the default fallback rendering will be applied.
func (c TPicker[T]) ItemRenderer2(fn func(wnd core.Window, item T, state *core.State[bool]) core.View) TPicker[T] {
	if fn == nil {
		c.renderToSelect2 = nil
	} else {
		c.renderToSelect2 = func(wnd core.Window, self TPicker[T], item T, state *core.State[bool]) core.View {
			return fn(wnd, item, state)
		}
	}

	if fn == nil {
		c.renderToSelect2 = func(wnd core.Window, self TPicker[T], item T, state *core.State[bool]) core.View {
			text := cleanMarkdown(self.stringer(item))
			resolve := strings.HasPrefix(text, "@")

			return ui.HStack(ui.Text(text).Resolve(resolve).LabelFor(state.ID())).Padding(ui.Padding{}.Vertical(ui.L16))
		}
	}

	return c
}

func (c TPicker[D]) Disabled(disabled bool) TPicker[D] {
	c.disabled = disabled
	return c
}

func (c TPicker[T]) pickerTable(wnd core.Window) (table core.View, quickFilter core.View) {
	filtered := make([]bool, len(c.values))
	hiddenEntries := 0
	if c.quickSearch.Get() != "" {

		// do not allocate strings, if we don't need the filter at all
		predicate := rquery.SimplePredicate[string](c.quickSearch.Get())

		for idx, value := range c.values {
			if !predicate(c.stringer(value)) {
				hiddenEntries++
				filtered[idx] = true
			}
		}

	}

	var quickSearchHelpText string
	if hiddenEntries > 0 {
		quickSearchHelpText = strXOfYShown.Get(wnd, i18n.Int("visible", len(filtered)-hiddenEntries), i18n.Int("total", len(c.values)))
	} else {
		quickSearchHelpText = strSearchXEntries.Get(wnd, i18n.Int("total", len(c.values)))
	}

	var noEntries core.View
	if len(c.values) == 0 {
		noEntries = ui.HStack(ui.Text(strNoEntries.Get(wnd)))
	}
	quickFilterVisible := c.quickFilterSupported && len(c.values) > 10
	selectAllVisible := c.multiselect.Get() && c.selectAllSupported && quickFilterVisible

	quickFilter = ui.HStack(
		ui.Image().
			Embed(heroSolid.MagnifyingGlass).
			Frame(ui.Frame{}.Size(ui.L16, ui.L16)),
		ui.TextField("", c.quickSearch.Get()).
			InputValue(c.quickSearch).
			Style(ui.TextFieldReduced).
			SupportingText(quickSearchHelpText).
			Frame(ui.Frame{}.FullWidth()),
	).Gap(ui.L4).
		Visible(quickFilterVisible).
		Frame(ui.Frame{MinHeight: ui.L64}.FullWidth()).Padding(ui.Padding{Left: ui.L8, Bottom: ui.L16})

	inputName := c.name
	if inputName == "" {
		inputName = fmt.Sprintf("name-id-%s", c.id)
	}

	renderedOptions := make([]core.View, 0)
	for i, value := range filtered {
		if value {
			continue
		}

		state := c.checkboxStates[i]

		if c.multiselect.Get() {
			renderedOptions = append(renderedOptions,
				ui.HStack(
					ui.Checkbox(state.Get()).InputChecked(state).ID(state.ID()).Name(inputName),
					c.renderToSelect2(wnd, c, c.values[i], state),
				).Alignment(ui.Leading).Gap(ui.L4),
			)
		} else {
			renderedOptions = append(renderedOptions,
				ui.HStack(
					ui.RadioButton(state.Get()).InputChecked(state).ID(state.ID()).Name(inputName),
					c.renderToSelect2(wnd, c, c.values[i], state),
				).Alignment(ui.Leading).Gap(ui.L4),
			)
		}
	}

	return ui.VStack(
		accessibility.Accessible(
			ui.VStack(
				ui.CheckboxField(strSelectAll.Get(wnd), c.selectAllCheckbox.Get()).InputValue(c.selectAllCheckbox).Visible(selectAllVisible),
				ui.If(quickFilterVisible,
					ui.Stack(
						ui.Stack().
							BackgroundColor(ui.ColorLine).
							Frame(ui.Frame{Height: ui.L1}.FullWidth()),
					).
						FullWidth().
						Padding(ui.Padding{}.Vertical(ui.L8)),
				),
			).
				Append(renderedOptions...).
				Alignment(ui.Leading).
				FullWidth().
				Padding(ui.Padding{}.Vertical(ui.L8)),
		).Label(strOptions.Get(wnd)),
		noEntries,
		c.detailView,
	).Frame(ui.Frame{}.FullWidth()), quickFilter
}

func (c TPicker[T]) DialogOptions(opts ...alert.Option) TPicker[T] {
	c.dlgOptions = append(c.dlgOptions, opts...)
	return c
}

// Dialog returns the dialog view as if pressed on the actual button.
func (c TPicker[T]) Dialog() core.View {
	// the window of the bound state, because a picker without values has no checkbox states
	wnd := c.targetSelectedState.Window()
	selectedCount := 0
	for _, state := range c.checkboxStates {
		if state.Get() {
			selectedCount++
		}
	}

	table, quickFilter := c.pickerTable(wnd)

	dlgOpts := make([]alert.Option, 0, 4+len(c.dlgOptions))
	dlgOpts = append(dlgOpts, alert.PreBody(quickFilter),
		alert.Cancel(func() {
			c.currentSelectedState.Set(c.targetSelectedState.Get())
			c.syncCheckboxStates(c.targetSelectedState)
		}),
		alert.Custom(func(close func(closeDlg bool)) core.View {
			// positive case
			return ui.PrimaryButton(func() {
				c.targetSelectedState.Set(c.currentSelectedState.Get())
				c.targetSelectedState.Notify() // invoke observers
				close(true)
			}).Title(strApplyX.Get(wnd, i18n.Int("count", selectedCount)))
		}))

	dlgOpts = append(dlgOpts, c.dlgOptions...)

	return alert.Dialog(c.title, table, c.pickerPresented, dlgOpts...)
}

func (c TPicker[T]) pickedStr(wnd core.Window) string {
	selected := c.targetSelectedState.Get()
	switch len(selected) {
	case 0:
		return strNothingSelected.Get(wnd)
	case 1:
		return c.stringer(selected[0])
	default:
		return strXSelected.Get(wnd, i18n.Int("count", len(selected)))
	}
}

func (c TPicker[T]) triggerAccessibleLabel(wnd core.Window) string {
	if c.label == "" {
		return c.pickedStr(wnd)
	}

	return c.label + ", " + c.pickedStr(wnd)
}

func (c TPicker[T]) triggerAccessibleDescription() string {
	if c.errorText != "" {
		return c.errorText
	}

	return c.supportingText
}

func (c TPicker[T]) Render(ctx core.RenderContext) core.RenderNode {
	if c.renderPicked == nil {
		return ui.VStack(
			c.Dialog(),
			accessibility.Accessible(
				ui.VStack(
					// the nested textbox would turn the button into a group for VoiceOver, thus the
					// button gets its own accessible name and description and the visuals are hidden
					accessibility.Accessible(
						ui.TextField(c.label, c.pickedStr(ctx.Window())).
							ID(c.id).
							Disabled(c.disabled).
							ReadOnly(true).
							Trailing(ui.Image().Embed(heroSolid.ChevronRight).Frame(ui.Frame{}.Size(ui.L16, ui.L16))).
							ErrorText(c.errorText).
							SupportingText(c.supportingText).
							FullWidth(),
					).Hidden(true),
				).
					ID(c.id+"-trigger").
					Action(func() {
						if c.disabled {
							return
						}
						c.pickerPresented.Set(true)
					}).
					FullWidth(),
			).
				Role(accessibility.RoleButton).
				Label(c.triggerAccessibleLabel(ctx.Window())).
				Description(c.triggerAccessibleDescription()).
				Invalid(c.errorText != "").
				Disabled(c.disabled),
		).
			Alignment(ui.Leading).
			Visible(!c.invisible).
			Frame(c.frame).
			Render(ctx)
	} else {
		// TODO refactor me to use the picker.TButton
		borderColor := ui.Color("")
		backgroundColor := ui.Color("")
		if c.disabled {
			backgroundColor = ""
			borderColor = ui.ColorIconsMuted
		} else {
			borderColor = ui.ColorText
		}

		inner := ui.HStack(
			c.Dialog(),
			c.renderPicked(c, c.targetSelectedState.Get()),
			ui.Spacer(),
			ui.Image().Embed(heroSolid.ChevronRight).Frame(ui.Frame{}.Size(ui.L16, ui.L16)),
		).
			ID(c.id).
			Gap(ui.L8).
			BackgroundColor(backgroundColor).
			FocusedBorder(ui.Border{}.Color(ui.I0).Width(ui.L1)).
			Frame(ui.Frame{}.FullWidth()).
			Border(ui.Border{}.Color(borderColor).Width(ui.L1).Radius("0.375rem")).
			Padding(ui.Padding{}.All(ui.L8))

		if !c.disabled {
			inner = inner.(ui.THStack).Action(func() {
				if c.disabled {
					return
				}
				c.pickerPresented.Set(true)
			})

			inner = inner.(ui.THStack).HoveredBorder(ui.Border{}.Color(ui.I0).Width(ui.L1).Radius("0.375rem"))
		}

		return ui.VStack(
			ui.IfElse(c.errorText == "",
				ui.If(c.label != "", ui.Text(c.label).Font(ui.Font{Size: ui.L14, LineHeight: "1.25rem"}).Color(borderColor).LabelFor(c.id)),
				ui.HStack(
					ui.Image().StrokeColor(ui.SE0).Embed(heroSolid.XMark).Frame(ui.Frame{}.Size(ui.L20, ui.L20)),
					ui.Text(c.label).Font(ui.Font{Size: ui.L16}).Color(ui.SE0),
				),
			),
			inner,
			ui.IfElse(c.errorText == "",
				ui.If(c.supportingText != "", ui.Text(c.supportingText).Font(ui.Font{Size: "0.75rem"}).Color(ui.ST0)),
				ui.Text(c.errorText).Font(ui.Font{Size: "0.75rem"}).Color(ui.SE0),
			),
		).Alignment(ui.Leading).
			Gap(ui.L4).
			Visible(!c.invisible).
			Frame(c.frame).
			Render(ctx)
	}
}

var regexMarkdownLink = regexp.MustCompile(`\[(.*?)\]\((.*?)\)`)

func cleanMarkdown(str string) string {
	if maybeMarkdown(str) {
		return regexMarkdownLink.ReplaceAllStringFunc(str, func(s string) string {
			start := strings.IndexRune(s, '[')
			end := strings.IndexRune(s, ']')
			return s[start+1 : end]
		})
	}

	return str
}

func maybeMarkdown(str string) bool {
	return strings.IndexRune(str, '[') >= 0 && strings.IndexRune(str, ']') >= 0 && strings.IndexRune(str, '(') >= 0 && strings.IndexRune(str, ')') >= 0
}
