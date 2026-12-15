// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

// browser answers the calls of a tab by hand, to control the events and their ids like the frontend.
type browser struct {
	t     *testing.T
	w     *nagotest.Window
	wnd   core.Window
	count int
}

func openBrowser(t *testing.T) *browser {
	t.Helper()

	b := &browser{t: t}
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.tab")
		cfg.RootView(".", func(wnd core.Window) core.View {
			b.wnd = wnd
			return ui.PrimaryButton(func() { b.count++ }).Title("count")
		})
	})
	b.w = app.Open(t, nil, ".")

	return b
}

// send sends the event like the frontend.
func (b *browser) send(evt proto.NagoEvent) {
	b.t.Helper()

	if err := b.w.Scope().Dispatch(evt); err != nil {
		b.t.Fatal(err)
	}
}

// call returns the call with the given index, as soon as the backend has made it.
func (b *browser) call(after int) *proto.CallRequested {
	b.t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if calls := b.w.AsyncCalls(); len(calls) > after {
			return calls[after]
		}

		time.Sleep(time.Millisecond)
	}

	b.t.Fatal("the backend has not called the frontend")
	return nil
}

func TestTab_RepeatsADiscardedClick(t *testing.T) {
	b := openBrowser(t)
	before := len(b.w.AsyncCalls())

	done := make(chan error, 1)
	go func() {
		done <- core.NewTab(b.wnd).Operate(context.Background(), core.Operation{Action: core.OperateClick, Ref: 1})
	}()

	// the window has been rendered in between, so the backend does not know the callback any more
	first := b.call(before)
	b.send(&proto.FunctionCallRequested{Ptr: 1 << 40, RID: 1000})
	b.send(&proto.CallResolved{CallPtr: first.CallPtr, RID: 1000, Ret: &proto.RetVoid{}})

	second := b.call(before + 1)
	if _, ok := second.Call.(*proto.CallOperate); !ok || second.CallPtr == first.CallPtr {
		t.Fatalf("expected the same operation again, but got %#v", second)
	}

	select {
	case err := <-done:
		t.Fatalf("returned before the click has been executed: %v", err)
	default:
	}

	// a discarded click of the user meanwhile is none of our business
	b.send(&proto.FunctionCallRequested{Ptr: 1 << 40, RID: 1001})
	// the encoding of the protocol omits an empty answer
	b.send(&proto.CallResolved{CallPtr: second.CallPtr, RID: 1002})

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if calls := b.w.AsyncCalls(); len(calls) != before+2 {
		t.Fatalf("expected two operations, but got %d", len(calls)-before)
	}
}

func TestTab_GivesUp(t *testing.T) {
	b := openBrowser(t)
	before := len(b.w.AsyncCalls())

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- core.NewTab(b.wnd).Operate(ctx, core.Operation{Action: core.OperateClick, Ref: 1})
	}()

	call := b.call(before)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected error: %v", err)
	}

	// a late answer has no effect
	b.w.Settle()
	b.send(&proto.CallResolved{CallPtr: call.CallPtr, RID: 1000, Ret: &proto.RetVoid{}})
	b.w.Settle()
}

func TestTab_ReportsTheReasonOfTheFrontend(t *testing.T) {
	b := openBrowser(t)
	before := len(b.w.AsyncCalls())

	done := make(chan error, 1)
	go func() {
		done <- core.NewTab(b.wnd).Operate(context.Background(), core.Operation{Action: core.OperatePress, Text: "Escape"})
	}()

	call := b.call(before)
	if op := call.Call.(*proto.CallOperate); op.Action != proto.OperatePress || op.Text != "Escape" || op.Ref != 0 {
		t.Fatalf("unexpected call %#v", op)
	}

	b.send(&proto.CallResolved{CallPtr: call.CallPtr, RID: 1000, Ret: &proto.RetError{Message: "gone", Code: 500}})

	var asyncErr core.AsyncError
	if err := <-done; !errors.As(err, &asyncErr) || asyncErr.Message != "gone" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestTab_EndsWithItsWindow(t *testing.T) {
	b := openBrowser(t)
	before := len(b.w.AsyncCalls())
	tab := core.NewTab(b.wnd)

	done := make(chan error, 1)
	go func() {
		done <- tab.Operate(context.Background(), core.Operation{Action: core.OperateClick, Ref: 1})
	}()

	b.call(before)
	b.send(&proto.ScopeDestructionRequested{})
	if err := <-done; !errors.Is(err, core.ErrTabUnavailable) {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := tab.Reload(context.Background()); !errors.Is(err, core.ErrTabUnavailable) {
		t.Fatalf("unexpected error: %v", err)
	}
}
