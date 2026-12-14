// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"strings"

	"go.wdy.de/nago/application/localization/rstring"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui/accessibility"
)

// TDialog is a overlay component (Dialog).
// It represents a modal or popup window with optional title, body, and footer sections.
// The dialog can be aligned, styled with padding and frames, and may support or disable
// box-based layouts for its content.
type TDialog struct {
	uri              core.URI    // unique identifier for the dialog instance
	dlg              proto.Stack // internal protocol structure for layout
	preBody          core.View   // optional view rendered before the body
	body             core.View   // main content of the dialog
	footer           core.View   // optional footer content (e.g., buttons)
	title            core.View   // optional title displayed at the top
	titleX           core.View   // optional title element aligned differently (e.g., actions)
	alignment        Alignment   // alignment of the dialog content
	modalPadding     Padding     // padding around dialog content
	frame            Frame       // layout frame for sizing and positioning
	disableBoxLayout bool        // when true, disables box layout handling
}

// Dialog creates a new dialog with the given body content and default frame settings.
// By default, the dialog has a fixed width of 400dp, max width set to full, and max height
// limited to the viewport minus 12rem. On a compact viewport, e.g. at a high browser zoom level, the dialog drops
// its spacing to the screen edges, shrinks its header and footer and lifts the maximum height of the body, so that
// the body takes all the remaining room. A longer body scrolls. A body of the full width fills the dialog, a narrower
// one is centered.
func Dialog(body core.View) TDialog {
	return TDialog{
		frame: Frame{Width: L400, MaxWidth: Full, MaxHeight: "calc(100dvh - 12rem)"},
		body:  body,
	}
}

// Title sets the title view of the dialog, displayed at the top.
func (c TDialog) Title(title core.View) TDialog {
	c.title = title
	return c
}

// PreBody sets an optional view that will be rendered before the main body.
func (c TDialog) PreBody(v core.View) TDialog {
	c.preBody = v
	return c
}

// TitleX sets an additional title view, often used for actions or
// secondary title elements aligned differently from the main title.
func (c TDialog) TitleX(x core.View) TDialog {
	c.titleX = x
	return c
}

// Footer sets the footer view of the dialog, typically used for action buttons.
func (c TDialog) Footer(footer core.View) TDialog {
	c.footer = footer
	return c
}

// Alignment sets the alignment of the dialog content.
func (c TDialog) Alignment(alignment Alignment) TDialog {
	c.alignment = alignment
	return c
}

// ModalPadding sets the padding around the dialog content.
func (c TDialog) ModalPadding(padding Padding) TDialog {
	c.modalPadding = padding
	return c
}

// Frame sets the layout frame of the dialog, including size and positioning.
func (c TDialog) Frame(frame Frame) TDialog {
	c.frame = frame
	return c
}

// WithFrame applies a transformation function to the dialog's frame
// and returns the updated component.
func (c TDialog) WithFrame(fn func(Frame) Frame) TDialog {
	c.frame = fn(c.frame)
	return c
}

// DisableBoxLayout disables box layout handling for the dialog when set to true.
func (c TDialog) DisableBoxLayout(b bool) TDialog {
	c.disableBoxLayout = b
	return c
}

// Render builds and returns the protocol representation of the dialog.
func (c TDialog) Render(ctx core.RenderContext) proto.Component {
	footerHeight := tallOr(L60, "3rem")

	stack := VStack(
		If(c.title != nil, HStack(c.title, Spacer(), accessibility.Accessible(c.titleX).Label(rstring.ActionDialogClose.Get(ctx.Window()))).
			Alignment(Leading).
			BackgroundColor(ColorCardTop).
			Frame(Frame{}.FullWidth().PreventShrink()).
			Padding(Padding{Left: wideOr(L20, L8), Right: wideOr(L20, L8), Top: tallOr(L12, L4), Bottom: tallOr(L12, L4)}),
		),
		VStack(
			c.preBody,
			// Without a width, the scroll view would be as wide as its content, thus a body of the full width would
			// shrink. It does not align its content either, so the stack keeps a narrow body in the center.
			ScrollView(VStack(c.body).FullWidth()).FullWidth(),
		).
			// the minimum height of 0 lets the body shrink, if the dialog reaches its maximum height
			Frame(Frame{Width: Full, MinHeight: "0px", MaxHeight: unlimitedWhenCompact(c.frame.MaxHeight)}). // TODO strange mix of layout...
			Padding(Padding{Left: wideOr(L20, L8), Top: tallOr(L16, L8), Right: wideOr(L20, L8), Bottom: tallOr(L20, L8)}),

		// footer must spawn without padding
		If(c.footer != nil, HStack(c.footer).
			Alignment(Trailing).
			BackgroundColor(ColorCardFooter).
			Padding(Padding{}.Horizontal(wideOr(L16, L8))).
			Frame(Frame{Width: Full, Height: footerHeight, MinHeight: footerHeight}.PreventShrink()),
		),
	).
		HtmlTag("dialog").
		BackgroundColor(ColorCardBody).
		Border(Border{}.Radius(Length("calc(min(" + string(tallOr(L20, L8)) + ", " + string(wideOr(L20, L8)) + "))")).Elevate(4)).
		Frame(Frame{
			Height:    c.frame.Height,
			MinWidth:  c.frame.MinWidth,
			Width:     c.frame.Width,
			MaxWidth:  Length("calc(100% - 2 * " + wideOnly("1rem") + ")"), // TODO ... this looks wrong
			MaxHeight: Length("calc(100dvh - 2 * " + tallOnly("1rem") + ")"),
		})

	if c.disableBoxLayout {
		return stack.Render(ctx)
	}

	dlg := BoxAlign(c.alignment, stack).
		DisableOutsidePointerEvents(true).
		BackgroundColor(Color("#000000").WithTransparency(40)).Padding(dropWhenCompact(c.modalPadding))

	return dlg.Render(ctx)
}

// A dialog is compact on a viewport below these sizes, e.g. at a browser zoom of 400 %. A compact dialog drops its
// spacing to the screen edges and shrinks its header, footer and paddings, so that its content remains visible.
// The dialog switches between both layouts by CSS math functions, so that it follows the viewport without rendering.
const (
	dialogCompactHeight = "30rem"
	dialogCompactWidth  = "22rem"

	// a step from zero to the actual value, the factor just has to be large enough to make the transition invisible
	dialogCompactStep = "1000"
)

// DialogBodyFullHeight is the height for the body of a dialog, which fills the dialog up to its default maximum
// height. On a compact viewport, the body takes the room, which is left by the header and footer of the dialog.
const DialogBodyFullHeight Length = "calc(max(100dvh - 12rem, clamp(0px, (" + dialogCompactHeight + " - 100dvh) * " + dialogCompactStep + ", 100dvh)))"

// tallOnly returns a CSS math expression, which is l on a viewport higher than dialogCompactHeight and 0 otherwise.
func tallOnly(l string) string {
	return "clamp(0px, (100dvh - " + dialogCompactHeight + ") * " + dialogCompactStep + ", " + l + ")"
}

// wideOnly returns a CSS math expression, which is l on a viewport wider than dialogCompactWidth and 0 otherwise.
func wideOnly(l string) string {
	return "clamp(0px, (100dvw - " + dialogCompactWidth + ") * " + dialogCompactStep + ", " + l + ")"
}

// tallOr returns normal on a viewport higher than dialogCompactHeight and compact otherwise. Both must be plain
// lengths and normal must not be smaller than compact.
func tallOr(normal, compact Length) Length {
	return Length("calc(" + string(compact) + " + " + tallOnly(string(normal)+" - "+string(compact)) + ")")
}

// wideOr returns normal on a viewport wider than dialogCompactWidth and compact otherwise. Both must be plain
// lengths and normal must not be smaller than compact.
func wideOr(normal, compact Length) Length {
	return Length("calc(" + string(compact) + " + " + wideOnly(string(normal)+" - "+string(compact)) + ")")
}

// unlimitedWhenCompact keeps the given maximum height on a viewport higher than dialogCompactHeight and lifts it
// otherwise, so that only the maximum height of the dialog itself applies.
func unlimitedWhenCompact(maxHeight Length) Length {
	v, ok := cssMathOperand(maxHeight)
	if !ok {
		return maxHeight
	}

	return Length("calc(max(" + v + ", clamp(0px, (" + dialogCompactHeight + " - 100dvh) * " + dialogCompactStep + ", 100dvh)))")
}

// dropWhenCompact removes the vertical padding on a viewport below dialogCompactHeight and the horizontal padding
// on a viewport below dialogCompactWidth.
func dropWhenCompact(p Padding) Padding {
	drop := func(l Length, only func(string) string) Length {
		v, ok := cssMathOperand(l)
		if !ok || strings.HasPrefix(v, "-") {
			// negative paddings are margins, which are kept
			return l
		}

		return Length("calc(" + only(v) + ")")
	}

	return Padding{
		Top:    drop(p.Top, tallOnly),
		Bottom: drop(p.Bottom, tallOnly),
		Left:   drop(p.Left, wideOnly),
		Right:  drop(p.Right, wideOnly),
	}
}

// cssMathOperand returns the CSS value of the given length for the use within a CSS math function, like the
// frontend interprets it. It returns false for an empty length or a keyword like auto.
func cssMathOperand(l Length) (string, bool) {
	v := strings.TrimSpace(string(l))
	switch {
	case v == "" || v == "auto" || v == "none":
		return "", false
	case strings.HasPrefix(v, "calc"), strings.HasPrefix(v, "-"), v[0] == '.', v[0] >= '0' && v[0] <= '9':
		return v, true
	default:
		return "var(--" + v + ")", true
	}
}
