// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest

import (
	"errors"
	"fmt"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// An OperationFunc carries out an operation of an automated agent in place of the frontend, see [AnswerOperations]. It
// returns the element, which the number of the operation means: the window looks for the only match within the latest
// tree and clicks, types, chooses the option or presses the key like the frontend. Without a match or with more than
// one, it answers with an error and does nothing. A zero [Matcher] does nothing either, but answers with success.
//
// A returned error is sent as error of the frontend with its message, e.g. because the element is gone. Return
// [ErrOperationUnanswered] to leave the operation unanswered, like a frontend which never answers.
//
// The function is called by the goroutine, which delivers the events of the application to the window, thus it must
// neither block nor call any action of the window.
type OperationFunc func(op core.Operation) (Matcher, error)

// ErrOperationUnanswered is returned by an [OperationFunc] to leave an operation unanswered.
var ErrOperationUnanswered = errors.New("nagotest: operation unanswered")

// AnswerOperations lets the window carry out each operation of the application ([core.Tab.Operate] and the
// operate_screen tool of the ai completion ui package) using fn, see also [Window.AnswerOperations]. A window has no
// numbers of its own, so fn and the snapshot of [AnswerScreenshots] define them together:
//
//	nagotest.AnswerScreenshots(nagotest.StaticScreenshot(nil, `- button "Save" [ref=1]`)),
//	nagotest.AnswerOperations(func(op core.Operation) (nagotest.Matcher, error) {
//		return nagotest.Text("Save"), nil
//	}),
//
// Without it, or with a nil fn, a window records the operation as [Window.AsyncCalls] but never answers it, thus the
// caller runs into its timeout.
//
// If the operation opens another page, the window follows as soon as the test waits, e.g. by [Window.WaitFor].
func AnswerOperations(fn OperationFunc) OpenOption {
	return func(o *openOptions) {
		o.operations = fn
	}
}

// AnswerOperations replaces the function, which carries out the operations of the application, see the open option
// [AnswerOperations]. A nil fn leaves future operations unanswered.
func (w *Window) AnswerOperations(fn OperationFunc) {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	w.opts.operations = fn
}

// agentAnswer returns the function, which answers the capture or operation, or nil, if it stays unanswered or has to wait
// for a navigation. It is called while holding the mutex.
func (w *Window) agentAnswer(evt *proto.CallRequested) func() {
	shot, isShot := evt.Call.(*proto.CallScreenshot)
	if len(w.navigation) > 0 && (!isShot || bool(shot.Refs)) {
		w.agentCalls = append(w.agentCalls, evt)
		return nil
	}

	if isShot {
		return w.screenshotAnswer(evt.CallPtr, shot)
	}

	return w.operationAnswer(evt.CallPtr, evt.Call.(*proto.CallOperate))
}

// answerAgentCalls answers what had to wait for a navigation. It returns false, if there was nothing.
func (w *Window) answerAgentCalls() bool {
	w.mutex.Lock()
	var answers []func()
	for _, evt := range w.agentCalls {
		if answer := w.agentAnswer(evt); answer != nil {
			answers = append(answers, answer)
		}
	}
	w.agentCalls = nil
	w.mutex.Unlock()

	for _, answer := range answers {
		answer()
	}

	return len(answers) > 0
}

// operationAnswer returns the function, which carries out the operation and answers it, or nil, if it stays unanswered.
// It is called while holding the mutex.
func (w *Window) operationAnswer(ptr proto.Ptr, call *proto.CallOperate) func() {
	fn := w.opts.operations
	if fn == nil {
		return nil
	}

	op := core.Operation{Ref: int(call.Ref), Text: string(call.Text)}
	switch call.Action {
	case proto.OperateClick:
		op.Action = core.OperateClick
	case proto.OperateSetText:
		op.Action = core.OperateSetText
	case proto.OperateSelect:
		op.Action = core.OperateSelect
	case proto.OperatePress:
		op.Action = core.OperatePress
	}

	// the latest tree, which is only exchanged but never changed
	tree := w.tree

	return func() {
		m, err := fn(op)
		if errors.Is(err, ErrOperationUnanswered) {
			return
		}

		var evt proto.NagoEvent
		if err == nil && m.match != nil {
			evt, err = operationEvent(find(tree, nil, m), m, op)
		}

		var ret proto.CallRet = &proto.RetVoid{}
		if err != nil {
			// like the frontend, see callOperate in eventhandling.ts
			ret = &proto.RetError{Message: proto.Str(err.Error()), Code: 500}
		}

		// the request ids belong to the test, see screenshotAnswer
		for _, evt := range []proto.NagoEvent{evt, &proto.CallResolved{CallPtr: ptr, Ret: ret}} {
			if evt == nil {
				continue
			}

			if err := w.tr.send(w, evt); err != nil {
				w.mutex.Lock()
				w.errs = append(w.errs, "cannot answer operation: "+err.Error())
				w.mutex.Unlock()
			}
		}
	}
}

// operationEvent returns the event, which the frontend sends for the operation.
func operationEvent(nodes []Node, m Matcher, op core.Operation) (proto.NagoEvent, error) {
	if len(nodes) != 1 {
		return nil, fmt.Errorf("%s: found %d elements instead of one", m, len(nodes))
	}

	n := nodes[0]
	for _, reason := range []string{"Disabled", "Invisible"} {
		if c := firstOf(n, reason); c != nil {
			return nil, fmt.Errorf("%s: %T is %s", m, c, reason)
		}
	}

	var ptr proto.Ptr
	switch {
	case op.Action == core.OperateClick:
		ptr, _ = callbackOf(n, clickFields...)
	case op.Action == core.OperatePress && op.Text == "Escape":
		ptr, _ = callbackOf(n, "OnDismissRequest")
	case op.Action == core.OperatePress:
		ptr = ptrField(n.Component, "KeydownEnter")
	case op.Action == core.OperateSetText:
		if ptr := ptrField(n.Component, "InputValue"); ptr != 0 {
			return &proto.UpdateStateValueRequested{StatePointer: ptr, Value: proto.Str(op.Text)}, nil
		}
	case op.Action == core.OperateSelect:
		sel, ok := n.Component.(*proto.Select)
		if !ok || sel.InputValue == 0 {
			break
		}

		for _, o := range sel.Options {
			if string(o.Label) == op.Text {
				return &proto.UpdateStateValueRequested{StatePointer: sel.InputValue, Value: o.Value}, nil
			}
		}

		return nil, fmt.Errorf("%s: there is no option %q", m, op.Text)
	}

	if ptr == 0 {
		return nil, fmt.Errorf("%s: %T does not support the operation", m, n.Component)
	}

	return &proto.FunctionCallRequested{Ptr: ptr}, nil
}
