// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// TModal is a overlay component (Modal).
// It represents a modal or overlay container that displays content above all other views.
// A modal blocks interaction with the background unless configured as an overlay.
// It supports dismiss callbacks, positioning, and background scrolling behavior.
type TModal struct {
	content                  core.View       // content displayed inside the modal
	onDismissRequest         func()          // callback invoked when the modal is dismissed
	mtype                    proto.ModalType // modal type (default modal or overlay)
	top, left, right, bottom Length          // optional positioning values
	allowBackgroundScrolling bool            // whether background content can scroll while modal is open
	width                    Length          // width of a dock column
	captureExcluded          bool            // whether the content is left out of a screenshot
}

// Modal places the content and blocks the background controls. See also [Overlay] for a different behavior.
func Modal(content core.View) TModal {
	return TModal{content: content}
}

// Overlay supports absolut positions, which are indeed required to ensure that there is no transparent blocking
// view. The html frontend renderer has a problem to distinguish between capturing events for conventional modals
// and not capturing them as in [Modal] mode.
func Overlay(content core.View) TModal {
	return TModal{content: content, mtype: proto.ModalTypeOverlay, allowBackgroundScrolling: true}
}

// NotificationsOverlay is like Overlay, but with notifications modal type to be positions in front of other overlay
func NotificationsOverlay(content core.View) TModal {
	return TModal{content: content, mtype: proto.ModalTypeNotifications, allowBackgroundScrolling: true}
}

// DefaultDockWidth is the width of a [Dock] column without an explicit [TModal.Width].
const DefaultDockWidth = L320

// Dock places the content as a column at the right edge of the window over its full height, e.g. for an assistant
// or an inspector beside the page. The frontend keeps the width of the column free for the regular content, which
// becomes narrower, and for dialogs, their dimmed backdrop, overlays and notifications, which all stay left of the
// column. Unlike any other content, the column stays operable while a dialog ([Modal]) is open: it is not blocked
// for the keyboard or assistive technologies, the tab key may move the focus into it and out again, it scrolls and
// neither a click nor a key press within it dismisses the dialog. A dialog, which would be wider than the room left
// of the column, is shrunk to that room and scrolls within it.
//
// A dock never blocks the background, never locks the scrolling of the page and its dismiss request is never called,
// thus close it by not rendering it anymore. Its content is always excluded from a screenshot, as if
// [TModal.CaptureExcluded] was set, and an image of the whole page ends left of the column (see
// [core.Window.Screenshot]). The column has the given [TModal.Width] or [DefaultDockWidth], but never more than the
// window. Multiple docks are placed side by side. As long as no dock is rendered, nothing of the above changes.
func Dock(content core.View) TModal {
	return TModal{content: content, mtype: proto.ModalTypeDock, allowBackgroundScrolling: true}
}

// Width sets the width of a [Dock] column, e.g. [L320] or "26.25rem". Other modal types ignore it.
func (c TModal) Width(width Length) TModal {
	c.width = width
	return c
}

// CaptureExcluded leaves the content of the modal out of the image and the accessibility snapshot of a screenshot
// (see [core.Window.Screenshot] and the inspect_screen tool of the ai completion ui package), e.g. for a floating
// assistant, which should not see itself. Everything else, e.g. a dialog or the page behind, is still captured. A
// [Dock] is always excluded.
func (c TModal) CaptureExcluded(excluded bool) TModal {
	c.captureExcluded = excluded
	return c
}

// Top sets the top offset of the modal.
func (c TModal) Top(top Length) TModal {
	c.top = top
	return c
}

// AllowBackgroundScrolling configures whether background content can scroll
// while the modal is open.
func (c TModal) AllowBackgroundScrolling(allowBackgroundScrolling bool) TModal {
	c.allowBackgroundScrolling = allowBackgroundScrolling
	return c
}

// Left sets the left offset of the modal.
func (c TModal) Left(left Length) TModal {
	c.left = left
	return c
}

// Right sets the right offset of the modal.
func (c TModal) Right(right Length) TModal {
	c.right = right
	return c
}

// Bottom sets the bottom offset of the modal.
func (c TModal) Bottom(bottom Length) TModal {
	c.bottom = bottom
	return c
}

// OnDismissRequest sets an event handler for the dismiss event
func (c TModal) OnDismissRequest(fn func()) TModal {
	c.onDismissRequest = fn
	return c
}

// Render builds and returns the protocol representation of the modal.
func (c TModal) Render(context core.RenderContext) core.RenderNode {
	return &proto.Modal{
		Content:                  render(context, c.content),
		ModalType:                c.mtype,
		OnDismissRequest:         context.MountCallback(c.onDismissRequest),
		Top:                      c.top.ora(),
		Left:                     c.left.ora(),
		Right:                    c.right.ora(),
		Bottom:                   c.bottom.ora(),
		AllowBackgroundScrolling: proto.Bool(c.allowBackgroundScrolling),
		Width:                    c.dockWidth(),
		CaptureExcluded:          proto.Bool(c.captureExcluded),
	}
}

// dockWidth returns the width of the column, which only a dock has.
func (c TModal) dockWidth() proto.Length {
	if c.mtype != proto.ModalTypeDock {
		return ""
	}

	if c.width == "" {
		return DefaultDockWidth.ora()
	}

	return c.width.ora()
}
