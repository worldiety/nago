// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package places

import (
	"iter"

	"go.wdy.de/nago/pkg/gostrict/std/list"
	"go.wdy.de/nago/pkg/gostrict/std/text"
)

// Named is an interface, whose value refers to an object.
type Named interface{ Text() string }

// Act has a function in a field.
type Act struct {
	Do func(n int32)
	N  int32
	S  string
}

type Entry struct {
	P   Pair
	Who Named
}

type Labeled[T any] struct {
	V T
	S string
}

func eval[T any](f func() T) T { return f() }

// digits has only numbers, which are still valid, but wrong, if one of them is taken for another one.
func digits(a, b, c, d int32) int32 {
	b += 5
	return a*1000 + eval(func() int32 { return b })*100 + c*10 + d
}

func wholeParam(n int32, s string) string {
	n++
	return eval(func() string { return text.FromInt(n) }) + s
}

func fieldParam(s Act, who Named, n int32) string {
	s.S = "new"
	return eval(func() string { return s.S }) + who.Text() + text.FromInt(n)
}

func funcParam(before Named, s Act, l list.List[string], after Named) string {
	sum := int32(0)
	s.Do = func(n int32) { sum += n }
	eval(func() int32 { s.Do(3); return s.N })
	return before.Text() + text.FromInt(sum) + l.GetOr(0, "none") + after.Text()
}

// sameParams has parameters of the same type, one of which is still valid, but wrong, if it is taken for the other one.
func sameParams(n Pair, a, b list.List[string]) string {
	n.N++
	return eval(func() string { return n.Text() }) + a.GetOr(0, "none")
}

// ptrParam needs no function literal, because the method takes the address of the parameter.
func ptrParam(p Pair, s string, who Named) string {
	p.Inc()
	return p.Text() + s + who.Text()
}

// allParams changes every other parameter, some of which have no name.
func allParams(a string, _ int32, b Pair, c string, _ Named, d Pair, e string, more list.List[string]) string {
	a += "!"
	b.Inc()
	d.N = 0
	e += "?"
	get := func() string { return a + b.Text() + d.Text() + e }
	return get() + c + more.GetOr(1, "none")
}

// With changes its receiver, while the parameters follow it.
func (p Pair) With(s string, who Named) string {
	p.N *= 2
	return eval(func() string { return p.Text() }) + s + who.Text()
}

// Tag changes the receiver of an instance, whose size depends on the type argument.
func (l Labeled[T]) Tag(s string, who Named) string {
	l.S += "+"
	return eval(func() string { return l.S }) + s + who.Text()
}

func pairs(n int32) iter.Seq2[Pair, Named] {
	return func(yield func(Pair, Named) bool) {
		for k := int32(0); k < n; k++ {
			if !yield(Pair{A: "p", N: k}, Pair{A: "q", N: k * k}) {
				return
			}
		}
	}
}

// Params changes parameters, which live in cells, while other ones follow them.
func Params(kind string, n int32) string {
	p := Pair{A: "a", N: n}
	act := Act{Do: func(int32) {}, N: n, S: "old"}
	out := ""
	switch kind {
	case "digits":
		return text.FromInt(digits(1, 2, 3, 4))
	case "whole":
		return wholeParam(n, "s")
	case "field":
		return fieldParam(act, p, n) + act.S
	case "func":
		return funcParam(p, act, list.Of("l"), Pair{A: "z", N: n})
	case "same":
		return sameParams(p, list.Of("first"), list.Of("second"))
	case "pointer method":
		return ptrParam(p, "s", p) + p.Text()
	case "all":
		return allParams("a", n, p, "c", p, Pair{A: "d", N: n}, "e", list.Of("x", "y")) + p.Text()
	case "receiver":
		return p.With("s", p) + p.Text()
	case "generic receiver":
		return Labeled[Pair]{V: p, S: "g"}.Tag("s", p) + Labeled[int32]{V: n, S: "h"}.Tag("t", p)
	case "literal":
		lit := func(q Pair, s string, k int32, who Named) string {
			q.Inc()
			k++
			return eval(func() string { return q.Text() + text.FromInt(k) }) + s + who.Text()
		}
		return lit(p, "s", n, p) + p.Text()
	case "range":
		// the function of the body has the variables as its parameters
		for q, who := range pairs(n) {
			q.N += 10
			out += eval(func() string { return q.Text() }) + who.Text() + ","
		}
	case "range pointer method":
		for q, who := range pairs(n) {
			q.Inc()
			out += q.Text() + who.Text() + ","
		}
	case "range assigns":
		// the function of the body assigns the variables of the enclosing function
		var q Pair
		var who Named = p
		for q, who = range pairs(n) {
			out += q.Text() + who.Text() + ","
		}
		out += q.Text() + who.Text()
	case "range assigns fields":
		e := Entry{Who: p}
		for e.P, e.Who = range pairs(n) {
			out += e.P.Text() + e.Who.Text() + ","
		}
		out += e.P.Text() + e.Who.Text()
	case "range assigns one":
		var who Named = p
		for _, who = range pairs(n) {
			out += who.Text() + ","
		}
		out += who.Text()
	}
	return out
}
