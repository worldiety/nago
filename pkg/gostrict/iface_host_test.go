// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package gostrict_test

// The tests of this file check the call of a method of an interface, whose value is a value of a type of a header
// package or of the standard library, in the vm (wokoda N64, R-SCRIPT-HOST-IFACE, L-N64-1, L-N64-6): the call runs the
// same implementation as the direct call of the method at the value, the function of the host, the replacement, which
// the host gives under its name, or the native of the vm, with the same result, the function arguments wrapped like at
// the direct call, and with the position of the call of the method of the interface (gostrict.CallSite). Each row
// through an interface stands next to the same direct call, which shows the expected result; before N64, the call
// through the interface failed with "has no method".

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"go.wdy.de/nago/pkg/gostrict"
	"go.wdy.de/nago/pkg/gostrict/lib/ui"
	"go.wdy.de/nago/pkg/gostrict/std/js"
)

// ihHeader is a header with a handle T: its methods are functions of the host, Each calls its function argument at
// once, and the marker hidden, which the interface Marked requires, is only called by the host.
const ihHeader = `// Package hdr is a header of the host.
//
//gostrict:header
package hdr

import "go.wdy.de/nago/pkg/gostrict/std/js"

// T is a handle.
type T struct{ ref js.Ref }

// New returns a handle with the name.
//
//gostrict:host
func New(name string) T { return T{} }

// Name returns the name of the handle and the suffix, which the host gives it.
//
//gostrict:host
func (t T) Name(suffix string) string { return "" }

// Ok returns the zero value and false for an unknown key, like a column, which is NULL.
//
//gostrict:host
func (t T) Ok(key string) (int32, bool) { return 0, false }

// Each calls f with 1, 2 and 3.
//
//gostrict:host
//gostrict:calls now
func (t T) Each(f func(i int32)) {}

// Fail aborts the call with an error of the host.
//
//gostrict:host
func (t T) Fail(tag string) {}

// Marked is a sealed interface, whose marker only the host calls.
type Marked interface{ hidden() }

func (T) hidden() {}

// Show returns the name of the marked handle.
//
//gostrict:host
func Show(m Marked) string { return "" }
`

// ihProgram calls the methods directly and through interfaces of the program.
const ihProgram = `// Package p calls the methods of the handles of hdr.
package p

import (
	"iter"

	"llm.local/p/hdr"
	"go.wdy.de/nago/pkg/gostrict/std/dict"
	"go.wdy.de/nago/pkg/gostrict/std/list"
	"go.wdy.de/nago/pkg/gostrict/std/opt"
)

type pairs interface {
	All() iter.Seq2[int32, string]
}

type namer interface{ Name(suffix string) string }

type oker interface{ Ok(key string) (int32, bool) }

type eacher interface{ Each(f func(i int32)) }

type failer interface{ Fail(tag string) }

type both interface {
	namer
	oker
}

type lener interface{ Len() int32 }

type getter interface{ Get() (string, bool) }

type holder struct{ n namer }

func viaName(n namer) string { return n.Name("!") }

func asNamer(t hdr.T) namer { return t }

func NameDirect() string { return hdr.New("a").Name("!") }

func NameIface() string { return viaName(hdr.New("a")) }

func NameResult() string { return asNamer(hdr.New("a")).Name("!") }

func NameField() string { return holder{n: hdr.New("a")}.n.Name("!") }

func NameElem() string {
	l := list.Of[namer](hdr.New("a"))
	n, _ := l.Get(0)
	return n.Name("!")
}

func NameEmbedded() string {
	var b both = hdr.New("a")
	return b.Name("!")
}

func NameGeneric[N namer](n N) string { return n.Name("!") }

func NameTypeParam() string { return NameGeneric(hdr.New("a")) }

func NameValue() string {
	var n namer = hdr.New("a")
	f := n.Name //at:value
	return f("!")
}

func OkDirect() (int32, bool) { return hdr.New("a").Ok("null") }

func OkIface() (int32, bool) {
	var o oker = hdr.New("a")
	return o.Ok("null")
}

func EachDirect() int32 {
	sum := int32(0)
	hdr.New("a").Each(func(i int32) { sum += i })
	return sum
}

func EachIface() int32 {
	sum := int32(0)
	var e eacher = hdr.New("a")
	e.Each(func(i int32) { sum += i })
	return sum
}

func FailDirect() {
	hdr.New("a").Fail("direct") //at:faildirect
}

func FailIface() {
	var f failer = hdr.New("a")
	f.Fail("iface") //at:failiface
}

func Marker() string { return hdr.Show(hdr.New("m")) }

func LenDirect() int32 { return list.Of("a", "b").Len() }

func LenIface() int32 {
	var l lener = list.Of("a", "b")
	return l.Len()
}

func LenMap() int32 {
	m := dict.New[string, int32]()
	m.Set("x", 1)
	var l lener = m
	return l.Len()
}

func GetIface() (string, bool) {
	var g getter = opt.Some("x")
	return g.Get()
}

func AllIface() string {
	var p pairs = list.Of("a", "b")
	s := ""
	for _, v := range p.All() {
		s += v
	}
	return s
}

func ErrorIface() string {
	var e interface{ Error() string } = errorOf()
	return e.Error()
}
`

// ihError is a separate file, so that the errors package is imported only there.
const ihError = `package p

import "errors"

func errorOf() error { return errors.New("boom") }
`

var errIhFail = errors.New("aborted by the host")

// ihFuncs is the host of hdr: Name returns the name with the suffix and the marker r, which tells the replacement
// apart, Fail records the site of its call.
func ihFuncs(t *testing.T, replaced string, sites map[string]csSite, in *gostrict.Instance) gostrict.Funcs {
	const pre = "llm.local/p/hdr."
	return gostrict.Funcs{
		pre + "New": func(args []any) []any { return []any{js.NewRef(args[0].(string))} },
		pre + "T.Name": func(args []any) []any {
			name := args[0].(js.Ref).Value().(string)
			return []any{name + args[1].(string) + replaced}
		},
		pre + "T.Ok": func(args []any) []any {
			if args[1].(string) == "null" {
				return []any{int32(0), false}
			}
			return []any{int32(7), true}
		},
		pre + "T.Each": func(args []any) []any {
			cb, ok := args[1].(gostrict.Callback)
			if !ok {
				t.Errorf("the function argument of Each is no gostrict.Callback: %T", args[1])
				return nil
			}
			for i := int32(1); i <= 3; i++ {
				if _, err := cb.Call(i); err != nil {
					t.Errorf("the callback failed: %v", err)
				}
			}
			return nil
		},
		pre + "T.Fail": func(args []any) []any {
			sites[args[1].(string)] = csAsk(*in)
			gostrict.Abort(errIhFail)
			return nil
		},
		pre + "Show": func(args []any) []any {
			return []any{"shown"}
		},
	}
}

func ihCompile(t *testing.T) *gostrict.Bundle {
	t.Helper()
	prog, err := gostrict.LoadModules("llm.local/p", gostrict.Module{Path: "llm.local/p", Trusted: true, FS: fstest.MapFS{
		"p.go":     {Data: []byte(ihProgram)},
		"e.go":     {Data: []byte(ihError)},
		"hdr/h.go": {Data: []byte(ihHeader)},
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

// TestIfaceHostMethods: each call through an interface returns what the direct call returns, which stands next to it
// in the same row; the replacement row loads the same bundle with another function of the host under the same name.
func TestIfaceHostMethods(t *testing.T) {
	b := ihCompile(t)
	ctx := context.Background()
	for _, host := range []struct {
		name, marker string
	}{
		{"the host", ""},
		{"a replacement of the host under the same name", "+r"},
	} {
		t.Run(host.name, func(t *testing.T) {
			var in gostrict.Instance
			sites := map[string]csSite{}
			in, err := vmEngine.Load(ctx, b, ihFuncs(t, host.marker, sites, &in))
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			call := func(name string) []any {
				t.Helper()
				res, err := in.Call(ctx, name)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return res
			}
			for _, c := range []struct {
				name, direct string
				via          []string
				want         []any
			}{
				{"a method of the host through a parameter, a result, a field, an element, an embedded interface, a type parameter and a method value", "NameDirect",
					[]string{"NameIface", "NameResult", "NameField", "NameElem", "NameEmbedded", "NameTypeParam", "NameValue"}, []any{"a!" + host.marker}},
				{"false and the zero value of the host", "OkDirect", []string{"OkIface"}, []any{int32(0), false}},
				{"a function argument, which the host calls at once", "EachDirect", []string{"EachIface"}, []any{int32(6)}},
				{"list.List.Len, a native", "LenDirect", []string{"LenIface"}, []any{int32(2)}},
			} {
				t.Run(c.name, func(t *testing.T) {
					want := call(c.direct)
					if !gostrict.SameValues(want, c.want) {
						t.Fatalf("premise: the direct call %s = %v, want %v", c.direct, want, c.want)
					}
					for _, v := range c.via {
						if got := call(v); !gostrict.SameValues(got, want) {
							t.Errorf("%s = %v, the direct call %s = %v", v, got, c.direct, want)
						}
					}
				})
			}
			for _, c := range []struct {
				name string
				want []any
			}{
				{"LenMap", []any{int32(1)}},
				{"GetIface", []any{"x", true}},
				{"AllIface", []any{"ab"}},
				{"ErrorIface", []any{"boom"}},
				{"Marker", []any{"shown"}},
			} {
				t.Run("the standard library and the marker: "+c.name, func(t *testing.T) {
					if got := call(c.name); !gostrict.SameValues(got, c.want) {
						t.Errorf("%s = %v, want %v", c.name, got, c.want)
					}
				})
			}
			t.Run("an abort of the host through the interface like the direct one, at the site of the call of the interface", func(t *testing.T) {
				for _, c := range []struct{ export, tag string }{{"FailDirect", "direct"}, {"FailIface", "iface"}} {
					_, err := in.Call(ctx, c.export)
					if !errors.Is(err, errIhFail) {
						t.Errorf("%s: %v, want the abort of the host", c.export, err)
					}
					want := csSite{file: "llm.local/p/p.go", line: csLine(t, ihProgram, "fail"+c.tag), ok: true}
					if got := sites[c.tag]; got != want {
						t.Errorf("%s: site %v, want %v", c.export, got, want)
					}
				}
			})
		})
	}
}

// TestIfaceHostMethodValueSite: a method value of an interface calls the host with the position, where the program
// creates the value, like a method value of the handle itself (TestCallSite), not with the position of the method in
// the table of the type.
func TestIfaceHostMethodValueSite(t *testing.T) {
	src := strings.Replace(ihProgram, `func FailIface() {`, `func FailValue() {
	var f failer = hdr.New("a")
	g := f.Fail //at:failvalue
	hdr.New("b").Fail("between")
	g("value")
}

func FailIface() {`, 1)
	prog, err := gostrict.LoadModules("llm.local/p", gostrict.Module{Path: "llm.local/p", Trusted: true, FS: fstest.MapFS{
		"p.go":     {Data: []byte(src)},
		"e.go":     {Data: []byte(ihError)},
		"hdr/h.go": {Data: []byte(ihHeader)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	b, diags := gostrict.Emit(prog)
	if len(diags) > 0 {
		t.Fatal(diags.Text())
	}
	ctx := context.Background()
	var in gostrict.Instance
	sites := map[string]csSite{}
	funcs := ihFuncs(t, "", sites, &in)
	// Fail aborts only the call of the value, so that the call between records its site, too
	fail := funcs["llm.local/p/hdr.T.Fail"]
	funcs["llm.local/p/hdr.T.Fail"] = func(args []any) []any {
		if args[1].(string) == "between" {
			sites["between"] = csAsk(in)
			return nil
		}
		return fail(args)
	}
	in, err = vmEngine.Load(ctx, b, funcs)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if _, err := in.Call(ctx, "FailValue"); !errors.Is(err, errIhFail) {
		t.Fatalf("FailValue: %v, want the abort of the host", err)
	}
	if s := sites["between"]; !s.ok || s.line == csLine(t, src, "failvalue") {
		t.Errorf("premise: the call between has the site %v, not its own line", s)
	}
	want := csSite{file: "llm.local/p/p.go", line: csLine(t, src, "failvalue"), ok: true}
	if got := sites["value"]; got != want {
		t.Errorf("site %v, want %v", got, want)
	}
}

// TestIfaceHostUIMarker: a value of lib/ui becomes a ui.View, whose marker isView only the host calls, and renders
// like before N64.
func TestIfaceHostUIMarker(t *testing.T) {
	const src = `package p

import "go.wdy.de/nago/pkg/gostrict/lib/ui"

func View() ui.View { return ui.VStack(ui.Text("a"), ui.Text("b")) }
`
	prog, err := gostrict.LoadModules("llm.local/p", gostrict.Module{Path: "llm.local/p", FS: fstest.MapFS{"p.go": {Data: []byte(src)}}})
	if err != nil {
		t.Fatal(err)
	}
	b, diags := gostrict.Emit(prog)
	if len(diags) > 0 {
		t.Fatal(diags.Text())
	}
	in, err := vmEngine.Load(context.Background(), b, ui.Host())
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	res, err := in.Call(context.Background(), "View")
	if err != nil || len(res) != 1 || res[0] == nil {
		t.Errorf("View() = %v, %v", res, err)
	}
}
