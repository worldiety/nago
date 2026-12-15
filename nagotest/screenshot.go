// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image/png"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// A ScreenshotRequest is a capture request of the application to the frontend, see [core.Window.Screenshot] and the
// inspect_screen tool of the ai completion ui package.
type ScreenshotRequest struct {
	// Selector is the optional CSS selector, empty for the whole page.
	Selector string
	// Image and Snapshot tell, whether a PNG respective an accessibility snapshot have been requested.
	Image, Snapshot bool
	// MaxEdge is the requested limit of the longest edge of the PNG, zero for the frontend default.
	MaxEdge int
	// Refs tells, whether the snapshot shall number the elements, which can be operated, see [AnswerOperations].
	Refs bool
}

// A ScreenshotFunc answers a capture request in place of the frontend, see [AnswerScreenshots]. The window sends the
// returned screenshot, but like the frontend only the parts which have been requested: the PNG and its size only for
// [ScreenshotRequest.Image] and the snapshot only for [ScreenshotRequest.Snapshot]. A returned error is sent as error
// of the frontend with its message, thus [core.Window.Screenshot] fails with it. Return [ErrScreenshotUnanswered] to
// leave the request unanswered, like a frontend which never answers.
//
// The function is called by the goroutine, which delivers the events of the application to the window, thus it must
// neither block nor call any action of the window.
type ScreenshotFunc func(req ScreenshotRequest) (core.Screenshot, error)

// ErrScreenshotUnanswered is returned by a [ScreenshotFunc] to leave a capture request unanswered.
var ErrScreenshotUnanswered = errors.New("nagotest: screenshot unanswered")

// AnswerScreenshots lets the window answer each capture request of the application ([core.Window.Screenshot]) with
// the result of fn, like the frontend does, see also [Window.AnswerScreenshots]. Use [StaticScreenshot],
// [FailingScreenshot] or your own function. Without it, or with a nil fn, a window records the request as
// [Window.AsyncCalls] but never answers it, thus the caller runs into its timeout, unless the window goes away.
//
// The answer is sent while the request is received, also if a background task issues it while the test only waits,
// e.g. by [Window.WaitFor]. Within the same process ([App.Open]), the answer has been processed, once the window has
// settled, e.g. after [Window.Settle] or any action. Through a websocket or http ([Dial], [DialHTTP]), it is
// processed asynchronously.
func AnswerScreenshots(fn ScreenshotFunc) OpenOption {
	return func(o *openOptions) {
		o.screenshots = fn
	}
}

// AnswerScreenshots replaces the function, which answers capture requests of the application, see the open option
// [AnswerScreenshots]. A nil fn leaves future requests unanswered. Requests, which have been received before, are not
// answered again.
func (w *Window) AnswerScreenshots(fn ScreenshotFunc) {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	w.opts.screenshots = fn
}

// StaticScreenshot returns a [ScreenshotFunc], which answers each request with the given PNG and accessibility
// snapshot, whatever the selector. Width and height are read from the PNG, they are zero, if it cannot be decoded.
func StaticScreenshot(pngData []byte, snapshot string) ScreenshotFunc {
	var width, height int
	if cfg, err := png.DecodeConfig(bytes.NewReader(pngData)); err == nil {
		width, height = cfg.Width, cfg.Height
	}

	return func(req ScreenshotRequest) (core.Screenshot, error) {
		return core.Screenshot{PNG: pngData, Width: width, Height: height, Snapshot: snapshot}, nil
	}
}

// FailingScreenshot returns a [ScreenshotFunc], which answers each request with an error of the frontend with the
// given message, like a selector which matches nothing.
func FailingScreenshot(message string) ScreenshotFunc {
	return func(req ScreenshotRequest) (core.Screenshot, error) {
		return core.Screenshot{}, errors.New(message)
	}
}

// screenshotAnswer returns the function, which answers the capture request, or nil, if it stays unanswered. It is
// called while holding the mutex.
func (w *Window) screenshotAnswer(ptr proto.Ptr, call *proto.CallScreenshot) func() {
	fn := w.opts.screenshots
	if fn == nil {
		return nil
	}

	req := ScreenshotRequest{
		Selector: string(call.Selector),
		Image:    bool(call.Image),
		Snapshot: bool(call.Snapshot),
		MaxEdge:  int(call.MaxEdge),
		Refs:     bool(call.Refs),
	}

	return func() {
		shot, err := fn(req)
		if errors.Is(err, ErrScreenshotUnanswered) {
			return
		}

		var ret proto.CallRet
		if err != nil {
			// like the frontend, see callScreenshot in eventhandling.ts
			ret = &proto.RetError{Message: proto.Str(err.Error()), Code: 500}
		} else {
			res := &proto.RetScreenshot{Keep: true}
			if req.Image {
				res.PngBase64 = proto.Str(base64.StdEncoding.EncodeToString(shot.PNG))
				res.Width = proto.Uint(shot.Width)
				res.Height = proto.Uint(shot.Height)
			}

			if req.Snapshot {
				res.Snapshot = proto.Str(shot.Snapshot)
			}

			ret = res
		}

		// The request id stays zero: the answer is sent by the goroutine of the application and not by the test,
		// which owns the request ids, and nobody waits for a render of this answer.
		if err := w.tr.send(w, &proto.CallResolved{CallPtr: ptr, Ret: ret}); err != nil {
			w.mutex.Lock()
			w.errs = append(w.errs, "cannot answer screenshot: "+err.Error())
			w.mutex.Unlock()
		}
	}
}
