// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package places changes variables in place, by their fields, range clauses and methods with pointer receivers, while
// function literals share them and copies of them must stay as they are.
package places

import (
	"iter"

	"go.wdy.de/nago/pkg/gostrict/std/list"
	"go.wdy.de/nago/pkg/gostrict/std/text"
)

type Pair struct {
	A string
	N int32
}

func (p *Pair) Inc() { p.N++ }

func (p *Pair) Count() int32 { return p.N }

func (p *Pair) Self() *Pair { return p }

func (p Pair) Text() string { return p.A + text.FromInt(p.N) }

type Outer struct {
	P Pair
	S string
}

type Top struct {
	O Outer
}

type Cell[T any] struct {
	V T
}

// Wide is so big, that the vm would share its values, if the program never changed them.
type Wide struct {
	P                                        Pair
	A, B, C, D, E, F, G, H, I, J, K, L, M    string
	Q, R, S, T, U, V, W, X, Y, Z, AA, AB, AC float64
}

// The values of the types Box, Case, Slot and Crate change only by methods with pointer receivers of their fields.
// Nothing may assign a field of them, so that the methods alone make the copies necessary.
type (
	Box struct {
		P Pair
		S string
	}
	Case struct {
		B Box
	}
	Slot[T any] struct {
		P Pair
		V T
	}
	// Crate is as big as Wide
	Crate struct {
		P                                        Pair
		A, B, C, D, E, F, G, H, I, J, K, L, M    string
		Q, R, S, T, U, V, W, X, Y, Z, AA, AB, AC float64
	}
)

func (b *Box) Up() { b.P.Inc() }

type Shape interface{ isShape() }

func (p Pair) isShape() {}

// names yields the characters of s.
func names(s string) iter.Seq2[int32, string] {
	l := text.Chars(s)
	return func(yield func(int32, string) bool) {
		for i, c := range l.All() {
			if !yield(i, c) {
				return
			}
		}
	}
}

func upTo(n int32) iter.Seq[int32] {
	return func(yield func(int32) bool) {
		for i := range n {
			if !yield(i) {
				return
			}
		}
	}
}

func join(fs list.List[func() int32]) string {
	out := ""
	for _, f := range fs.All() {
		out += text.FromInt(f()) + ","
	}
	return out
}

// Fields assigns the fields of variables, which function literals and bodies of ranges over iterators share.
func Fields(n int32) string {
	// the literal sees the later assignment
	a := Pair{}
	read := func() string { return a.Text() }
	a.A = "a"
	(a).N = n
	out := read()

	// the function sees the assignment by the literal, also of a nested field and by a literal in a literal
	b := Top{O: Outer{S: "s"}}
	write := func() func() { return func() { b.O.P.A += "b"; b.O.P.N-- } }
	write()()
	write()()
	out += "|" + b.O.P.Text() + b.O.S

	// the body of a range over an iterator is a function, too
	c := Pair{}
	for v := range upTo(n) {
		c.N += v
		c.A = text.FromInt(v)
	}
	out += "|" + c.Text()

	// a copy stays as it is
	d := Pair{A: "d"}
	e := d
	l := list.Of(d)
	f := func() Pair { d.N += n; return d }
	g := f()
	f()
	out += "|" + d.Text() + e.Text() + g.Text() + l.GetOr(0, e).Text()

	// two variables change at once
	h, i := Pair{A: "h"}, Pair{A: "i"}
	both := func() string { return h.Text() + i.Text() }
	h.A, i.A = i.A, h.A
	h, i = i, h
	i.N = n
	out += "|" + both()

	j := Wide{}
	k := j
	wide := func() string {
		if j.AC > 0 {
			return j.P.Text() + j.K
		}
		return ""
	}
	j.P.A, j.K, j.AC = "p", "k", float64(n)
	return out + "|" + wide() + k.P.Text() + k.K
}

func param(p Pair, n int32) string {
	f := func() { p.N += n }
	f()
	f()
	return p.Text()
}

func named(n int32) (p Pair) {
	f := func() { p.N += n }
	f()
	p.A = "r"
	f()
	return
}

func set[T any](v, w T) T {
	c := Cell[T]{V: v}
	f := func() { c.V = w }
	f()
	return c.V
}

func shape(s Shape) string {
	switch v := s.(type) {
	case Pair:
		f := func() { v.A += "!" }
		f()
		f()
		return v.Text()
	}
	return ""
}

// Declared changes variables, which other statements than := declare.
func Declared(n int32) string {
	a := Pair{A: "a"}
	out := param(a, n) + a.Text() + named(n).Text() + "|" + shape(a) + a.Text() + "|" + set("old", "new") + text.FromInt(set(n, n+1))
	if p := (Pair{A: "if"}); p.N == 0 {
		f := func() { p.N = n }
		f()
		out += "|" + p.Text()
	}
	for _, p := range list.Of(a, a).All() {
		f := func() { p.N += n }
		f()
		out += "|" + p.Text()
	}
	return out + "|" + a.Text()
}

// Targets assigns variables and fields in the clauses of ranges, whose bodies do not use them.
func Targets(n int32) string {
	i, s := int32(-1), ""
	for i, s = range names("abc") {
	}
	out := text.FromInt(i) + s

	p := Pair{}
	for p.N, p.A = range names("abc") {
	}
	out += "|" + p.Text()

	q := Outer{}
	get := func() string { return q.P.Text() }
	for q.P.N, q.P.A = range list.Of("x", "y").All() {
	}
	out += "|" + get()
	for q.P.N = range n {
	}
	for _, q.S = range names("z") {
	}
	return out + "|" + get() + q.S
}

// Loops captures the variables of for statements, whose fields change: each iteration has its own.
func Loops(n int32) string {
	fs := list.New[func() int32]()
	for p := (Pair{}); p.N < n; p.N++ {
		fs.Append(func() int32 { return p.N })
	}
	out := join(fs)

	fs = list.New[func() int32]()
	for i, o := int32(0), (Top{}); i < n; i, o.O.P.N = i+1, o.O.P.N+2 {
		if i == 1 {
			continue
		}
		// the literal of an iteration changes only its variable
		fs.Append(func() int32 { o.O.P.N += 10; return i*100 + o.O.P.N })
	}
	out += "|" + join(fs) + join(fs)

	fs = list.New[func() int32]()
	for p := (Pair{}); p.N < n; {
		fs.Append(func() int32 { return p.N })
		p.N++
	}
	out += "|" + join(fs)

	// a method with a pointer receiver may keep its pointer
	fs = list.New[func() int32]()
	ps := list.New[*Pair]()
	for p := (Pair{}); p.N < n; p.Inc() {
		fs.Append(p.Count)
		ps.Append(p.Self())
	}
	out += "|" + join(fs)
	for _, p := range ps.All() {
		out += p.Text()
	}
	return out
}

func incValue(p Pair) int32 {
	f := p.Inc
	f()
	return p.N
}

func incField(b Box) int32 {
	b.P.Inc()
	f := b.P.Inc
	f()
	return b.P.N
}

func incCrate(c Crate) int32 {
	c.P.Inc()
	return c.P.N
}

func incSlot[T any](v T) string {
	s := Slot[T]{V: v}
	c := s
	s.P.Inc()
	return s.P.Text() + c.P.Text()
}

// Methods changes copies by methods with pointer receivers, also of their fields and without a call.
func Methods(n int32) string {
	p := Pair{N: n}
	out := text.FromInt(incValue(p)) + p.Text()

	a := Box{P: p}
	b := a
	a.P.Inc()
	out += "|" + a.P.Text() + b.P.Text() + text.FromInt(incField(b)) + b.P.Text()

	c := Case{B: a}
	d := c
	c.B.Up()
	l := list.Of(c)
	e := l.GetOr(0, d)
	e.B.Up()
	out += "|" + c.B.P.Text() + d.B.P.Text() + e.B.P.Text() + l.GetOr(0, d).B.P.Text()

	f := &Case{B: a}
	g := *f
	f.B.P.Inc()
	out += "|" + f.B.P.Text() + g.B.P.Text()

	h := Crate{P: p}
	i := h
	get := func() string { return h.P.Text() }
	h.P.Inc()
	return out + "|" + get() + i.P.Text() + text.FromInt(incCrate(h)) + get() + "|" + incSlot("a") + incSlot(n)
}

// Once evaluates the target of an operator once.
func Once(n int32) string {
	o := &Outer{}
	calls := int32(0)
	get := func() *Outer {
		calls++
		return o
	}
	get().P.N++
	get().P.N += n
	get().P.N--
	(*get()).P.N++
	return text.FromInt(calls) + "," + text.FromInt(o.P.N)
}

// The values of package variables use function literals like functions.
var (
	counted = func() int32 {
		n := int32(0)
		inc := func() { n++ }
		inc()
		inc()
		return n
	}()
	changed = func() string {
		p := Pair{}
		for i, s := range names("ab") {
			p.A += s
			p.N = i
		}
		p.Inc()
		return p.Text()
	}()
	found = func() string {
		for i, s := range names("abc") {
			if i == 1 {
				return s
			}
		}
		return ""
	}()
	total = func(n int32) int32 {
		sum := int32(0)
		for p, _ := (Pair{}), (Pair{}); p.N < n; p.N++ {
			sum++
		}
		for v := range upTo(n) {
			sum += v
		}
		return sum
	}
)

func Globals(n int32) string {
	return text.FromInt(counted) + changed + found + text.FromInt(total(n))
}
