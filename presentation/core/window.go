// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"context"
	"log/slog"
	"time"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/std/async"
	"go.wdy.de/nago/presentation/proto"
	"golang.org/x/text/language"
)

// ImportFilesOptions describe an import of files, which the user picks, see [Window.ImportFiles], or drops onto an area
// of the window. Either OnCompletion or OnSelect is required.
type ImportFilesOptions struct {
	// ID of your import request. If empty, an automatic ID based on your structure
	// is created, which may work. If your structure changes between renderings,
	// consider using a unique static ID.
	ID       string
	Multiple bool
	// Directories lets the user select entire folders with all of their files, see [SelectedFile.Path]. A large folder
	// arrives step by step, thus OnSelect is called multiple times. The dialog of a browser offers either files or
	// folders, thus [Window.ImportFiles] lets the user pick a single folder then, while an area accepts both.
	Directories bool
	// MaxBytes limits the size of each file. The browser refuses a larger one and explains it to the user, and the
	// server rejects it anyway. Zero defaults to 512MiB for OnCompletion and means no limit for OnSelect.
	MaxBytes         int64
	AllowedMimeTypes []string
	// OnCompletion may be performance optimized and thus may be called from
	// a non-ui goroutine. Thus, be careful of data races, when modifying your state.
	// Note, that keeping the file reference is illegal and may cause anything from resource
	// leaks to mal functions. Process data (e.g. by copying) within the completion handler entirely.
	//
	// The server stores each file temporarily before. Use OnSelect for files, which may not fit there. See [PathOf] for
	// the folder of a file.
	OnCompletion func(files []File)
	// OnSelect is called with the files, which the user has selected, before any content has been transferred. It
	// decides about each of them, see [SelectedFile], and may receive them without storing them temporarily, see
	// [ReceiveStreams]. It is called from a non-ui goroutine, with at most 100 files each time. Like OnCompletion, it
	// always belongs to what the user has seen at the moment of the selection, no matter what has been rendered in the
	// meantime, even with the same ID.
	OnSelect func(files []SelectedFile)
	// DecideWithin is how long a file waits for the decision after OnSelect. Then it is rejected, because undecided
	// files block those behind them in a large folder. Zero defaults to 10 minutes. A form, which receives its files
	// not before the user submits it, needs more.
	DecideWithin time.Duration
}

// defaultDecideWithin is the default of [ImportFilesOptions.DecideWithin].
const defaultDecideWithin = 10 * time.Minute

// defaultMaxImportBytes is the limit of a file for [ImportFilesOptions.OnCompletion], which is stored temporarily.
const defaultMaxImportBytes = 512 << 20

func (o ImportFilesOptions) IsZero() bool {
	return o.ID == "" && !o.Multiple && !o.Directories && o.MaxBytes == 0 && len(o.AllowedMimeTypes) == 0 && o.OnCompletion == nil && o.OnSelect == nil
}

// check panics, if the options are not usable, and applies the defaults.
func (o ImportFilesOptions) check() ImportFilesOptions {
	if (o.OnCompletion == nil) == (o.OnSelect == nil) {
		panic("either OnCompletion or OnSelect is required")
	}

	if o.DecideWithin <= 0 {
		o.DecideWithin = defaultDecideWithin
	}

	o.MaxBytes = o.Limit()
	return o
}

// Limit is the greatest size of a file or zero, if there is no limit, see MaxBytes.
func (o ImportFilesOptions) Limit() int64 {
	switch {
	case o.MaxBytes > 0:
		return o.MaxBytes
	case o.OnCompletion != nil:
		return defaultMaxImportBytes
	default:
		return 0
	}
}

type ExportFilesOptions struct {
	// ID of your export request. If empty, an automatic ID based on your structure
	// is created, which may work. If your structure changes between renderings,
	// consider using a unique static ID.
	ID string
	// Files is the pull way of sending a file.
	Files []File
}

func ExportFileBytes(name string, buf []byte) ExportFilesOptions {
	return ExportFilesOptions{
		ID: name,
		Files: []File{
			MemFile{
				Filename: name,
				Bytes:    buf,
			},
		},
	}
}

type DestroyObserverOption int

func (DestroyObserverOption) inputListenerOption() {}

const (
	// DestroyOnReset means that the observer is called
	// on window resets which also happens on each redraw of the same view without
	// actually destroying the window or scope.
	DestroyOnReset DestroyObserverOption = iota + 1

	// DestroyOnClose means that the observer is called only on actual window closes or scope destructions.
	// A normal redraw cycle of the same view will not trigger this observer.
	DestroyOnClose
)

type InputListenerOption interface {
	inputListenerOption()
}

// A Window owns the lifecycle of a component and is part of a Scope.
// Ora does not define (yet) what a window is.
// However, obviously every component lives inside a window of the frontend and navigation is related to that.
// Today, a frontend client must treat a scope as a window.
type Window interface {

	// Navigation allows access to the window navigation.
	Navigation() Navigation

	// Values contains those values, which have been passed from the callers, e.g. intent parameters or url query
	// parameters. This depends on the actual frontend.
	Values() Values

	// Subject is never nil. Use [auth.Source.Audit] for permission handling.
	// You must not keep the identity instance over a long time, because
	// it will change over time, either due to refreshing tokens or because the user is logged out.
	Subject() auth.Subject

	// UpdateSubject sets the current subject and renders the window again, like the change of a [State]. Nil is the
	// anonymous user. If the window is already anonymous and stays so, nothing is rendered, thus a view may log out
	// with each render.
	UpdateSubject(subject auth.Subject)

	// Context returns the wire-lifetime context. Contains additional injected types like User or Logger.
	Context() context.Context

	// Session returns access to the technical client identity. This identity is usually assigned by the server
	// using a cookie mechanic. It is the same for all browser windows and tabs of the same browser instance.
	//
	// Note, that this is different from the allocated scope which is connected over the wire (usually a websocket).
	// A scope is uniquely assigned either to none or exact one client instance (usually a browser tab).
	// If you hit the refresh button in a browser, the scope id is lost and the client will (re-)connect using
	// a new unique random scope id.
	Session() session.UserSession

	// Locale returns the negotiated language tag or locale identifier between the frontend and the backend.
	Locale() language.Tag

	// Location returns negotiated time zone location.
	Location() *time.Location

	// Info returns the screen metrics.
	Info() WindowInfo

	// ExportFiles takes all contained files and tries to offer them to the user using whatever is native for the
	// actual frontend. For example, a browser may just download these files but an Android frontend may show
	// a _send multiple intent_. See also AsURI which does not trigger such intent and is used
	// to stream data into the frontend. A browser gets a link, which delivers the files only to the session and the
	// user of this window, as long as the window shows the current page, see [LinkOwner].
	ExportFiles(options ExportFilesOptions)

	// ImportFiles is the opposite of SendFiles. The identity of the request is
	// derived by the given identifier. If the ID is empty, a structural identifier is
	// automatically created.
	ImportFiles(options ImportFilesOptions)

	// SetColorScheme requests that the frontend changes the theme or color scheme, e.g. to dark or light mode.
	// The frontend may ignore or just not support a specific theme.
	SetColorScheme(ColorScheme)

	// SetFonts requests the frontend to update its available fonts.
	SetFonts(fonts Fonts)

	// Application returns the parent application.
	Application() *Application

	// Path returns the current active navigation path.
	Path() NavigationPath

	// AddDestroyObserver registers an observer which is called in end-of-life situations of the window.
	// The default behavior is
	AddDestroyObserver(fn func(), opts ...DestroyObserverOption) (removeObserver func())

	// Clipboard gives access to the frontend clipboard.
	Clipboard() Clipboard

	// Logout tries to invalidate and logout the current subject. It is not a failure to logout an invalid or anon
	// subject.
	Logout() error

	// MediaDevices returns an api access to the frontends attached media devices.
	MediaDevices() MediaDevices

	// Screenshot asks the frontend to capture its current render state as PNG and/or as a textual
	// accessibility snapshot. It is intended as a feedback channel for automated agents. See
	// [ScreenshotOptions]. The capture leaves out docks and modals, which are excluded from it (see ui.Dock and
	// ui.TModal.CaptureExcluded), and a selector never matches anything within them.
	Screenshot(opts ScreenshotOptions) *async.Future[Screenshot]

	// Bundle returns the currently localized and resolved resource bundle.
	Bundle() *i18n.Bundle

	// Post schedules the given func to the event looper of the window. Returns true if the func was placed into
	// the event queue. Returns false on failure, e.g. if the window or looper has been destroyed. A Post is useful
	// to prevent kinds of logical data races during rendering and concurrent state modifications. Even though
	// states are technically free of races, their mutation during rendering may cause unwanted side effects.
	Post(fn func()) bool

	// PostDelayed waits the given delay until executing the func using the windows event loop. It is not guaranteed
	// that the func is ever executed, because the window may get destroyed before.
	PostDelayed(fn func(), delay time.Duration)

	// RequestFocus requires a specific element to acquire the users focus, e.g. by placing a cursor into a component
	// and show OSD keyboard.
	RequestFocus(id string)

	// AddInputListener registers a listener for the given set of input events on the element with the given id.
	// Only events whose type is contained in the types slice will be delivered. Passing an empty types slice
	// will not register any listener at all on the frontend, which is useful to optimize event handling
	// performance by avoiding unnecessary DOM event registrations and round-trips.
	// The default DestroyOption is DestroyOnReset, which means that the listener is automatically removed on
	// window resets, which also happens on each redraw of the same view without actually
	// destroying the window or scope. If you want to keep the listener alive across resets
	// and only remove it on actual window closes or scope destructions, use DestroyOnClose.
	//
	// If opts is empty, the listener will automatically register the following events:
	// 				core.InputEventInvalidate,
	//				core.InputEventPointerDown,
	//				core.InputEventPointerMove,
	//				core.InputEventPointerUp,
	//				core.InputEventPointerCancel,
	AddInputListener(elemID string, fn func(evt InputEvent), opts ...InputListenerOption) (close func())
}

type InputEventType uint64

func (InputEventType) inputListenerOption() {}

const (
	InputEventPointerUp     = InputEventType(proto.InputEventPointerUp)
	InputEventPointerDown   = InputEventType(proto.InputEventPointerDown)
	InputEventPointerMove   = InputEventType(proto.InputEventPointerMove)
	InputEventPointerCancel = InputEventType(proto.InputEventPointerCancel)
	InputEventKeyDown       = InputEventType(proto.InputEventKeyDown)
	InputEventKeyUp         = InputEventType(proto.InputEventKeyUp)
	InputEventInvalidate    = InputEventType(proto.InputEventInvalidate)
	InputEventMouseDown     = InputEventType(proto.InputEventMouseDown)
	InputEventMouseEnter    = InputEventType(proto.InputEventMouseEnter)
	InputEventMouseLeave    = InputEventType(proto.InputEventMouseLeave)
	InputEventMouseOut      = InputEventType(proto.InputEventMouseOut)
	InputEventMouseMove     = InputEventType(proto.InputEventMouseMove)
	InputEventMouseOver     = InputEventType(proto.InputEventMouseOver)
	InputEventMouseUp       = InputEventType(proto.InputEventMouseUp)
	InputEventMouseWheel    = InputEventType(proto.InputEventMouseWheel)
	InputEventPointerLeave  = InputEventType(proto.InputEventPointerLeave)
	InputEventPointerOut    = InputEventType(proto.InputEventPointerOut)
	InputEventPointerOver   = InputEventType(proto.InputEventPointerOver)
	InputEventBlur          = InputEventType(proto.InputEventBlur)
)

// InputEvent is an event of the input devices at an element, see [Window.AddInputListener]. A program of the
// gostrict subset in the frontend receives the same events as go.wdy.de/nago/pkg/gostrict/lib/input.Event.
type InputEvent struct {
	Type InputEventType
	// X and Y are the position in CSS pixels relative to the element.
	X float64
	Y float64
	// Code is the physical key of a key event, e.g. KeyA or ArrowLeft.
	Code string
	// PointerID distinguishes the pointers of a multi touch.
	PointerID int32
	// Buttons is the bit mask of the pressed buttons: 1 primary, 2 secondary, 4 auxiliary.
	Buttons uint32
	// Pressure of the pointer from 0 to 1.
	Pressure float64
	Shift    bool
	Ctrl     bool
	Alt      bool
	Meta     bool
	// DeltaX, DeltaY and DeltaZ are the amounts of a wheel event in pixels.
	DeltaX float64
	DeltaY float64
	DeltaZ float64
	// Key is the value of the key, which respects the keyboard layout, e.g. a or Enter.
	Key string
	// Repeat tells, whether the key is held down.
	Repeat bool
}

// Colors returns a type safe value based ColorSet instance.
func Colors[CS ColorSet](wnd Window) CS {
	var zero CS
	scope := wnd.(*scopeWindow)

	scheme := scope.parent.windowInfo.ColorScheme
	if scheme == System {
		scheme = scope.parent.windowInfo.SystemColorScheme
	}

	set, knownScheme, ok := scope.parent.app.colorSet(scheme, zero.Namespace())
	if !knownScheme {
		slog.Error("could not find color set for scheme", "scheme", scheme)
		return zero.Default(scheme).(CS)
	}

	if !ok {
		slog.Error("could not find color set for namespace", "scheme", scheme, "namespace", zero.Namespace())
		return zero.Default(scheme).(CS)
	}

	return set.(CS)
}

// GlobalSettings reads with Super-User permission any Settings from the window.
func GlobalSettings[T settings.GlobalSettings](wnd Window) T {
	loadGlobal, ok := FromContext[settings.LoadGlobal](wnd.Context(), "")
	if !ok {
		slog.Error("failed to load global settings use case from application system service")
		var zero T
		return zero
	}

	return settings.ReadGlobal[T](loadGlobal)
}
