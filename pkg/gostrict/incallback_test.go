// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package gostrict_test

// The tests of gostrict.InCallback (wokoda N87, R-SCRIPT-GS-INPUT-OWN): a host function asks InCallback while it runs
// and records the answer by a tag. Each row stands next to its counter row: within a callback of the host, of a fast
// call and of list.SortFunc it is true, after the callback in the same host function and in the program after it false
// again; an entry point, which a callback calls, begins without a callback, but its aspect answers for the call of the
// entry point. Besides, gostrict.ReturnError within a callback of list.SortFunc aborts the whole call instead of ending
// the entry point through the library.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"go.wdy.de/nago/pkg/gostrict"
	"go.wdy.de/nago/pkg/gostrict/engine/gojaengine"
	"go.wdy.de/nago/pkg/gostrict/engine/vm"
)

// icAnswer is an answer of gostrict.InCallback.
type icAnswer struct {
	callback, ok bool
}

var (
	icNone     = icAnswer{}
	icCallback = icAnswer{callback: true, ok: true}
	icCall     = icAnswer{callback: false, ok: true}
)

// errIcReject is the error, with which the host function Reject ends its entry point.
var errIcReject = errors.New("rejected by the host")

const icHeader = `// Package hdr asks the host, whether a call runs within a callback.
//
//gostrict:header
package hdr

// Probe records the answer.
//
//gostrict:host
func Probe(tag string) {}

// Reject records the answer and ends its entry point with an error.
//
//gostrict:host
func Reject(tag string) {}

// Each records the answer, calls f and records the answer again.
//
//gostrict:host
//gostrict:calls now
func Each(tag string, f func(i int32)) {}

// EachFast is Each with a fast call of f.
//
//gostrict:host
//gostrict:calls now
func EachFast(tag string, f func(i int32)) {}

// Keep keeps f, which the host calls after the call.
//
//gostrict:host
//gostrict:calls later
func Keep(f func(i int32)) {}
`

const icA = `// Package a is the outer entry point.
package a

import (
	"go.wdy.de/nago/pkg/gostrict/std/list"
	"llm.local/c/b"
	"llm.local/c/hdr"
)

func Main(mode string) (string, error) {
	switch mode {
	case "plain":
		hdr.Probe("plain")
	case "each":
		hdr.Each("each", func(i int32) {
			hdr.Probe("each.inner")
			hdr.Each("nested", func(i int32) {
				hdr.Probe("nested.inner")
			})
			hdr.Probe("each.inner.after")
		})
		hdr.Probe("after.each")
	case "fast":
		hdr.EachFast("fast", func(i int32) {
			hdr.Probe("fast.inner")
		})
		hdr.Probe("after.fast")
	case "sort":
		list.SortFunc(list.Of[int32](2, 1), func(x, y int32) int32 {
			hdr.Probe("sort.inner")
			return x - y
		})
		hdr.Probe("after.sort")
	case "entry":
		hdr.Each("entry", func(i int32) {
			if _, err := b.Main("probe"); err != nil {
				hdr.Probe("entry.failed")
			}
		})
	case "keep":
		hdr.Keep(func(i int32) {
			hdr.Probe("kept.inner")
		})
	case "reject":
		if _, err := b.Main("reject"); err != nil {
			return "value " + err.Error(), nil
		}
	case "sortreject":
		list.SortFunc(list.Of[int32](2, 1), func(x, y int32) int32 {
			hdr.Reject("sortreject")
			return x - y
		})
		return "sorted", nil
	}
	return "ok", nil
}
`

const icB = `// Package b is the nested entry point.
package b

import "llm.local/c/hdr"

func Main(mode string) (string, error) {
	if mode == "reject" {
		hdr.Reject("reject")
	}
	hdr.Probe("b." + mode)
	return "b", nil
}
`

// icHost records the answers of InCallback by tag; the aspect records them in $enter and $exit of each entry point by
// "enter <entry>" and "exit <entry>".
type icHost struct {
	t    *testing.T
	mu   sync.Mutex
	in   gostrict.Instance
	seen map[string]icAnswer
	kept gostrict.Callback
}

func (h *icHost) record(tag string) {
	callback, ok := gostrict.InCallback(h.in)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen[tag] = icAnswer{callback: callback, ok: ok}
}

// get returns the answer by tag; the test fails, if the tag has not been recorded.
func (h *icHost) get(t *testing.T, tag string) icAnswer {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	a, ok := h.seen[tag]
	if !ok {
		t.Fatalf("premise: no %s in %v", tag, h.seen)
	}
	return a
}

func (h *icHost) reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen = map[string]icAnswer{}
}

func (h *icHost) Enter(entry string) error {
	h.record("enter " + entry)
	return nil
}

func (h *icHost) Exit(entry string, err error) {
	h.record("exit " + entry)
}

func (h *icHost) funcs() gostrict.Funcs {
	const p = "llm.local/c/"
	return gostrict.Funcs{
		p + "hdr.Probe": func(args []any) []any {
			h.record(args[0].(string))
			return nil
		},
		p + "hdr.Reject": func(args []any) []any {
			h.record(args[0].(string))
			gostrict.ReturnError(errIcReject)
			return nil
		},
		p + "hdr.Each": func(args []any) []any {
			tag := args[0].(string)
			h.record("host " + tag + " before")
			if _, err := args[1].(gostrict.Callback).Call(int32(1)); err != nil {
				h.t.Errorf("the callback of %s failed: %v", tag, err)
			}
			h.record("host " + tag + " after")
			return nil
		},
		p + "hdr.EachFast": func(args []any) []any {
			tag := args[0].(string)
			fc, ok := args[1].(gostrict.FastCallback)
			if !ok {
				h.t.Errorf("premise: the callback of %s is no gostrict.FastCallback: %T", tag, args[1])
				return nil
			}
			w := fc.Begin()
			w.Int32(1)
			_, err := fc.Invoke()
			h.record("host " + tag + " invoked")
			fc.End()
			if err != nil {
				h.t.Errorf("the fast call of %s failed: %v", tag, err)
			}
			h.record("host " + tag + " after")
			return nil
		},
		p + "hdr.Keep": func(args []any) []any {
			h.kept = args[0].(gostrict.Callback)
			return nil
		},
	}
}

// icCompile compiles the program c with the entry points a.Main and b.Main.
func icCompile(t *testing.T) *gostrict.Bundle {
	t.Helper()
	prog, err := gostrict.LoadRoots([]string{"llm.local/c/a", "llm.local/c/b"}, gostrict.Module{Path: "llm.local/c", Trusted: true, FS: fstest.MapFS{
		"a/a.go":   {Data: []byte(icA)},
		"b/b.go":   {Data: []byte(icB)},
		"hdr/h.go": {Data: []byte(icHeader)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if diags := gostrict.Check(prog); len(diags) > 0 {
		t.Fatal(diags.Text())
	}
	b, diags := gostrict.Emit(prog)
	if len(diags) > 0 {
		t.Fatal(diags.Text())
	}
	return b
}

func TestInCallback(t *testing.T) {
	ctx := context.Background()
	h := &icHost{t: t, seen: map[string]icAnswer{}}
	in, err := new(vm.Engine).Load(ctx, icCompile(t), h.funcs().WithAspect(h))
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	h.in = in
	const a, b = "llm.local/c/a.Main", "llm.local/c/b.Main"

	call := func(t *testing.T, mode, want string) {
		t.Helper()
		h.reset()
		res, err := in.Call(ctx, a, mode)
		if err != nil || len(res) == 0 || res[0] != want {
			t.Fatalf("%s: %v, %v, want %q", mode, res, err, want)
		}
	}
	expect := func(t *testing.T, rows map[string]icAnswer) {
		t.Helper()
		for tag, want := range rows {
			if got := h.get(t, tag); got != want {
				t.Errorf("%s: %+v, want %+v", tag, got, want)
			}
		}
	}

	if callback, ok := gostrict.InCallback(in); callback || ok {
		t.Errorf("before a call: %v, %v, want none", callback, ok)
	}

	t.Run("a call of the program itself, no function of the host in the aspect of the outermost entry point", func(t *testing.T) {
		call(t, "plain", "ok")
		expect(t, map[string]icAnswer{"plain": icCall, "enter " + a: icNone, "exit " + a: icNone})
	})
	t.Run("Callback.Call: within the callback, also nested, and false again after it", func(t *testing.T) {
		call(t, "each", "ok")
		expect(t, map[string]icAnswer{
			"host each before":   icCall,
			"each.inner":         icCallback,
			"host nested before": icCallback,
			"nested.inner":       icCallback,
			"host nested after":  icCallback,
			"each.inner.after":   icCallback,
			"host each after":    icCall,
			"after.each":         icCall,
		})
	})
	t.Run("a fast call: within the callback, false again after Invoke", func(t *testing.T) {
		call(t, "fast", "ok")
		expect(t, map[string]icAnswer{"fast.inner": icCallback, "host fast invoked": icCall, "host fast after": icCall, "after.fast": icCall})
	})
	t.Run("a callback of a library: within the comparison of list.SortFunc, false again after it", func(t *testing.T) {
		call(t, "sort", "ok")
		expect(t, map[string]icAnswer{"sort.inner": icCallback, "after.sort": icCall})
	})
	t.Run("an entry point, which a callback calls, begins without a callback, its aspect answers for its call", func(t *testing.T) {
		call(t, "entry", "ok")
		expect(t, map[string]icAnswer{"enter " + b: icCallback, "b.probe": icCall, "exit " + b: icCallback, "host entry after": icCall})
	})
	t.Run("a callback between two calls", func(t *testing.T) {
		call(t, "keep", "ok")
		if h.kept == nil {
			t.Fatal("premise: Keep did not keep the callback")
		}
		h.reset()
		if _, err := h.kept.Call(int32(1)); err != nil {
			t.Fatal(err)
		}
		expect(t, map[string]icAnswer{"kept.inner": icCallback})
	})
	t.Run("ReturnError without a callback ends the nested entry point with the error as its result", func(t *testing.T) {
		call(t, "reject", "value "+errIcReject.Error())
		expect(t, map[string]icAnswer{"reject": icCall})
	})
	t.Run("ReturnError within a callback of list.SortFunc aborts the whole call", func(t *testing.T) {
		h.reset()
		res, err := in.Call(ctx, a, "sortreject")
		if err == nil {
			t.Fatalf("the call returned %v without an error, want an abort", res)
		}
		if !errors.Is(err, errIcReject) || !strings.Contains(err.Error(), "within a callback") {
			t.Errorf("the abort returned %v, want the error of Reject within a callback", err)
		}
		expect(t, map[string]icAnswer{"sortreject": icCallback, "exit " + a: icNone})
		// the next call begins without a callback
		call(t, "plain", "ok")
		expect(t, map[string]icAnswer{"plain": icCall})
	})
}

// TestInCallbackOtherEngine: goja runs the same program and host function, but answers nothing.
func TestInCallbackOtherEngine(t *testing.T) {
	ctx := context.Background()
	h := &icHost{t: t, seen: map[string]icAnswer{}}
	in, err := new(gojaengine.Engine).Load(ctx, icCompile(t), h.funcs().WithAspect(h))
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	h.in = in
	if _, err := in.Call(ctx, "llm.local/c/a.Main", "sort"); err != nil {
		t.Fatal(err)
	}
	if got := h.get(t, "sort.inner"); got != icNone {
		t.Errorf("goja answers %+v, want none", got)
	}
}
