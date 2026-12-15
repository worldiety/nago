// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/presentation/proto"
)

var (
	// ErrTabUnavailable is returned by a [Tab] whose window is not backed by a live frontend any more.
	ErrTabUnavailable = errors.New("the tab is not available")

	// ErrTabSubjectChanged is returned by a [Tab], if another user is signed in than at its creation.
	ErrTabSubjectChanged = errors.New("another user is signed in")

	// ErrTabNoPage is returned by [Tab.Open] if there is no such page.
	ErrTabNoPage = errors.New("there is no such page")

	// ErrTabNoFormerPage is returned by [Tab.Back] if there is no former page, which the tab has shown since its
	// creation.
	ErrTabNoFormerPage = errors.New("there is no former page")

	// ErrTabStale is returned by [Tab.Operate] if the window renders too often, so that each attempt referred to an
	// outdated tree.
	ErrTabStale = errors.New("the screen changes too often")
)

// OperateAction is what [Tab.Operate] does with an element.
type OperateAction int

const (
	// OperateClick clicks the element.
	OperateClick OperateAction = iota + 1

	// OperateSetText replaces the text of a field by [Operation.Text] and submits it, as if the user had left the
	// field.
	OperateSetText

	// OperateSelect chooses the option of a select, whose label is [Operation.Text].
	OperateSelect

	// OperatePress presses the key [Operation.Text], which is either Enter within a field or Escape. The latter needs
	// no element.
	OperatePress
)

// Operation is a single action of [Tab.Operate].
type Operation struct {
	Action OperateAction

	// Ref is the number of the element within a snapshot, see [ScreenshotOptions.Refs].
	Ref int

	// Text depends on the action.
	Text string
}

// TabScreenshot is the result of [Tab.Screenshot].
type TabScreenshot struct {
	Screenshot

	// Path is the page, which has been captured.
	Path NavigationPath
}

const (
	// tabStaleRetries is how often a click is repeated, which the backend has discarded, because the window has been
	// rendered in between. A discarded click has no effect, so repeating it is safe.
	tabStaleRetries = 3

	// tabNavigationTimeout is how long the frontend may take to request another page.
	tabNavigationTimeout = 5 * time.Second

	// tabBackgroundTimeout is how long a capture waits for background work like [OnAppear].
	tabBackgroundTimeout = time.Second
)

// Tab lets an automated agent, e.g. a language model which tries out a user interface, operate the frontend of a
// [Window] like a person. Navigating to another page creates a new [Window], but the tab stays the same: it always
// refers to the window, which the browser tab currently shows.
//
// Everything happens with the permissions of the signed in user, and the actions are real. There is no permission
// involved, because the agent can only do, what the user could do by hand. The developer must wire it explicitly. A tab
// refuses to work, as soon as another user is signed in than at its creation.
//
// The methods block until the frontend has answered or the context is done, so they must never be called from the event
// loop, e.g. while rendering or from an action. A tab costs nothing until it is used.
type Tab struct {
	wnd    Window
	scope  *Scope
	owner  user.ID
	path   proto.RootViewID
	values Values
}

// NewTab returns the tab, which shows the given window.
func NewTab(wnd Window) *Tab {
	t := &Tab{wnd: wnd}
	if w, ok := wnd.(*scopeWindow); ok {
		t.scope = w.parent
		t.owner = w.Subject().ID()
		t.path = w.factory
		t.values = w.Values()
	}

	return t
}

// Screenshot is like [Window.Screenshot], but captures whatever page the tab currently shows. If another page has just
// been requested, it waits until the page has arrived, and it also gives background work like [OnAppear] a moment.
func (t *Tab) Screenshot(ctx context.Context, opts ScreenshotOptions) (TabScreenshot, error) {
	if t.scope == nil {
		// e.g. a window which is not backed by a scope
		if t.wnd == nil {
			return TabScreenshot{}, ErrTabUnavailable
		}

		shot, err := awaitScreenshot(ctx, t.wnd, opts)
		return TabScreenshot{Screenshot: shot, Path: t.wnd.Path()}, err
	}

	deadline := time.Now().Add(tabBackgroundTimeout)
	for {
		t.awaitBackground(ctx, deadline)

		ans, err := t.call(ctx, opts.call())
		if err != nil {
			return TabScreenshot{}, err
		}

		// the page may have arrived just now and still loads its data
		if t.scope.background.Load() > 0 && time.Now().Before(deadline) {
			continue
		}

		shot, err := newScreenshot(ans.ret)
		return TabScreenshot{Screenshot: shot, Path: ans.path}, err
	}
}

func awaitScreenshot(ctx context.Context, wnd Window, opts ScreenshotOptions) (shot Screenshot, err error) {
	done := make(chan struct{})
	var once sync.Once
	closeObserver := wnd.Screenshot(opts).Observe(func(s Screenshot, e error) {
		once.Do(func() {
			shot, err = s, e
			close(done)
		})
	})
	defer closeObserver()

	select {
	case <-done:
		return shot, err
	case <-ctx.Done():
		return Screenshot{}, ctx.Err()
	}
}

// Operate does something with an element of the page, which has been numbered by [Tab.Screenshot] using
// [ScreenshotOptions.Refs]. It returns after the action has been executed and its result has been rendered. An
// [AsyncError] is the reason of the frontend, why it has not even tried, e.g. because the element is gone, has changed
// its meaning since the screenshot, is disabled or blocked by a dialog. A field which does not accept a text, e.g.
// letters in a field for numbers, is the only exception: it is empty afterwards.
//
// If the context is done before the frontend has answered, it is unknown whether the action has been executed.
func (t *Tab) Operate(ctx context.Context, op Operation) error {
	var action proto.OperateAction
	switch op.Action {
	case OperateClick:
		action = proto.OperateClick
	case OperateSetText:
		action = proto.OperateSetText
	case OperateSelect:
		action = proto.OperateSelect
	case OperatePress:
		action = proto.OperatePress
	default:
		return fmt.Errorf("unknown action %d", op.Action)
	}

	if op.Ref < 0 {
		return fmt.Errorf("invalid ref %d", op.Ref)
	}

	for range 1 + tabStaleRetries {
		ans, err := t.call(ctx, &proto.CallOperate{Action: action, Ref: proto.Uint(op.Ref), Text: proto.Str(op.Text)})
		if err != nil {
			return err
		}

		switch ret := ans.ret.(type) {
		case nil, *proto.RetVoid:
			// the encoding omits an answer without any content
			if !ans.stale {
				return nil
			}
		case *proto.RetError:
			return newAsyncError(ret)
		default:
			return fmt.Errorf("unexpected result of an operation: %T", ret)
		}
	}

	return ErrTabStale
}

// Open navigates to another page and returns, when the page has been rendered.
func (t *Tab) Open(ctx context.Context, path NavigationPath, values Values) error {
	return t.navigate(ctx, func(wnd *scopeWindow) error {
		if !t.scope.hasPage(proto.RootViewID(path)) {
			return fmt.Errorf("%w: %s", ErrTabNoPage, path)
		}

		wnd.Navigation().ForwardTo(path, values)
		return nil
	})
}

// Back returns to the former page. The page at which the tab has been created is the first one, because what comes
// before may even be another website.
func (t *Tab) Back(ctx context.Context) error {
	return t.navigate(ctx, func(wnd *scopeWindow) error {
		if wnd.factory == t.path && maps.Equal(wnd.Values(), t.values) {
			return ErrTabNoFormerPage
		}

		wnd.Navigation().Back()
		return nil
	})
}

// Reload creates the window of the current page again, so that its states start from the beginning, except for those of
// [TransientStateOf]. In contrast to [Navigation.Reload], the browser keeps its connection.
func (t *Tab) Reload(ctx context.Context) error {
	return t.do(ctx, func(wnd *scopeWindow) error {
		s := t.scope
		s.destroyView()
		s.handleNewComponentRequested(&proto.RootViewAllocationRequested{
			Locale:  proto.Locale(s.locale.String()),
			Factory: wnd.factory,
			Values:  wnd.Values().proto(),
		})

		return nil
	})
}

// hasPage tells, whether the path leads to a page of the application. The page for unknown paths does not count, see
// handleNewComponentRequested.
func (s *Scope) hasPage(path proto.RootViewID) bool {
	if !path.Valid() || path.IsWildcard() {
		return false
	}

	for id := range s.factories {
		if id != "_" && id.Matches(path) {
			return true
		}
	}

	return false
}

// do executes fn by the event loop with the window, which the tab currently shows.
func (t *Tab) do(ctx context.Context, fn func(wnd *scopeWindow) error) error {
	if t.scope == nil {
		return ErrTabUnavailable
	}

	done := make(chan error, 1)
	posted := t.scope.eventLoop.Post(func() {
		// the caller may have given up, while the event loop was busy
		if err := ctx.Err(); err != nil {
			done <- err
			return
		}

		if t.scope.destroyed.Load() || t.scope.allocatedRootView.IsNone() {
			done <- ErrTabUnavailable
			return
		}

		if t.scope.subject.Value().ID() != t.owner {
			done <- ErrTabSubjectChanged
			return
		}

		done <- fn(t.scope.allocatedRootView.Unwrap())
	})

	if !posted {
		return ErrTabUnavailable
	}

	select {
	case err := <-done:
		return err
	case <-t.scope.ctx.Done():
		return ErrTabUnavailable
	case <-ctx.Done():
		return ctx.Err()
	}
}

// navigate lets fn request another page from the frontend and waits until the frontend has in turn allocated it.
func (t *Tab) navigate(ctx context.Context, fn func(wnd *scopeWindow) error) error {
	var former *scopeWindow
	var formerValues *Values

	if err := t.do(ctx, func(wnd *scopeWindow) error {
		former, formerValues = wnd, wnd.values.Load()
		err := fn(wnd)
		// The navigation has set this to suppress the rendering of the current event, but this is none, so that it would
		// suppress the next one.
		t.scope.ignoreNextInvalidation.Store(false)
		return err
	}); err != nil {
		return err
	}

	deadline := time.Now().Add(tabNavigationTimeout)
	for {
		var arrived bool
		if err := t.do(ctx, func(wnd *scopeWindow) error {
			// the window is kept, if only the values have changed, but each allocation sets them again
			arrived = wnd != former || wnd.values.Load() != formerValues
			return nil
		}); err != nil {
			return err
		}

		if arrived {
			return nil
		}

		if time.Now().After(deadline) {
			return errors.New("the frontend has not opened the page in time")
		}

		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// awaitBackground waits for the background work of the window, but not for long, because a window may also work
// permanently.
func (t *Tab) awaitBackground(ctx context.Context, deadline time.Time) {
	for t.scope.background.Load() > 0 && time.Now().Before(deadline) && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
}

// tabAnswer is the answer of the frontend to a call, which belongs to the tab and not to a window.
type tabAnswer struct {
	ret proto.CallRet
	// stale tells, that the last event, which the frontend has sent before its answer, has been discarded.
	stale bool
	// path is the current page at the time of the answer.
	path NavigationPath
}

// call is like [AsyncCall], but the answer also arrives, if the call itself leads to another page, e.g. by a click.
func (t *Tab) call(ctx context.Context, args proto.CallArgs) (tabAnswer, error) {
	var ptr proto.Ptr
	answer := make(chan tabAnswer, 1)

	err := t.do(ctx, func(*scopeWindow) error {
		s := t.scope

		// The frontend processes messages in their order, so it operates the latest tree and not the one before.
		if s.dirty || s.hasDirtyStates() {
			s.forceRender(0)
			s.dirty = false
		}

		// The ids of the frontend start again, if the user reloads the page, so only those from now on count.
		s.staleRID = 0

		ptr = s.ids.nextAsync()
		if s.tabCalls == nil {
			s.tabCalls = map[proto.Ptr]func(evt *proto.CallResolved){}
		}

		s.tabCalls[ptr] = func(evt *proto.CallResolved) {
			ans := tabAnswer{ret: evt.Ret, stale: !evt.RID.IsZero() && evt.RID == s.staleRID}
			if s.allocatedRootView.IsSome() {
				ans.path = s.allocatedRootView.Unwrap().Path()
			}

			answer <- ans
		}

		s.Publish(&proto.CallRequested{CallPtr: ptr, Call: args})
		return nil
	})

	if err != nil {
		return tabAnswer{}, err
	}

	select {
	case ans := <-answer:
		return ans, nil
	case <-t.scope.ctx.Done():
		return tabAnswer{}, ErrTabUnavailable
	case <-ctx.Done():
		t.scope.eventLoop.Post(func() {
			delete(t.scope.tabCalls, ptr)
		})

		return tabAnswer{}, ctx.Err()
	}
}
