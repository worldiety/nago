// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package vmcode

import (
	"sync"
	"sync/atomic"
)

// Program is a compiled program. It never changes after its compilation and its package variables never change
// after their initialization, so all instances share it.
type Program struct {
	funcs   []*Func
	externs []*extern
	exports map[string]*Func
	// counters are the counters of the statements, if the program is compiled with a coverage, see Source.Counter
	counters []*atomic.Uint64
	// the constants of the bytecode
	nconst []uint64
	sconst []string
	rconst []any
	// the package variables, which init writes once, and those of each instance, which instInit writes
	globals     layout
	init        *Func
	instGlobals layout
	instInit    *Func
	// initMu guards the initialization of the package variables by the first machine, see NewMachine
	initMu   sync.Mutex
	initDone bool
	initErr  error
	gn       []uint64
	gs       []string
	gr       []any
	// types are the types, which instructions refer to, e.g. of new objects
	types []*tinfo
	// entries are the hooks of the entry points of a whole program
	entries []*entryInfo
	// byName are the records and variants of the boundary by their full name
	byName map[string]*tinfo
}

// Func is a compiled function.
type Func struct {
	name    string
	params  *tinfo
	results *tinfo
	// frame are the slots of the frame: the parameters, the variables and the temporaries
	frame layout
	code  []instr
	// calls are the call sites of the instructions of code, which refer to them by their index
	calls    []callSite
	aux      []aux
	closures []closureSite
	// body is the IR, which the backends translate
	body   []stmt
	locals layout
	// closure is the value of a function, which captures nothing, e.g. a callback
	closure *Closure
	// caps are the slots of the captured variables of a function literal, see [Closure]
	caps []capSlot
}

// capSlot is the place of a captured variable in the frame of a function literal.
type capSlot struct {
	at layout
	l  layout
}

// extern is a function of a header package, which the host implements.
type extern struct {
	name    string
	params  []*tinfo
	results *tinfo
	idx     int
	// variable is set for a variable of a header package, whose value the function returns
	variable bool
}

// callSite is the target of a call and the offset of its arguments and results in the frame of the caller.
type callSite struct {
	fn   *Func
	nat  *native
	ext  *extern
	base layout
	// method is the name of the method of an interface, whose arguments are in the slots at args
	method string
	args   layout
	argsL  layout
	// site is the position of a call of the host, see [eHost.site]
	site int32
}

// closureSite creates a closure of fn with the captured slots at caps into r[dst].
type closureSite struct {
	fn   *Func
	dst  int32
	caps []layout
}

// aux are the operands of an instruction, which do not fit into it, e.g. the slots of a struct.
type aux struct {
	t   *tinfo
	dst layout
	src layout
	off layout
}

// instr is an instruction: the operation and up to three operands, which are slots of the frame, constants,
// targets of jumps or indices of call sites.
type instr struct {
	op      op
	a, b, c int32
}

// object is a struct, which a pointer, a shared struct or an interface refers to.
type object struct {
	t *tinfo
	n []uint64
	s []string
	r []any
	// cache is the neutral value of a shared struct, which never changes, e.g. a style, which many cells of a
	// table refer to
	cache atomic.Pointer[any]
	// kept is the Go value of a shared struct, which a reader of a fast call keeps, see [Reader.Keep]
	kept atomic.Pointer[any]
}

func newObject(t *tinfo, l layout) *object {
	o := &object{t: t}
	if l.n > 0 {
		o.n = make([]uint64, l.n)
	}
	if l.s > 0 {
		o.s = make([]string, l.s)
	}
	if l.r > 0 {
		o.r = make([]any, l.r)
	}
	return o
}

// list is a list.List, list.Frozen or msg.Out. Element i occupies the slots from i times the layout of an
// element.
type list struct {
	n   []uint64
	s   []string
	r   []any
	len int32
}

// Closure is a function value: the function and the slots of the variables, which it captured, in the order of
// [Func.caps].
type Closure struct {
	fn *Func
	n  []uint64
	s  []string
	r  []any
}

// Name returns the full name of the function.
func (c *Closure) Name() string {
	return c.fn.name
}

type op uint8

const (
	opNop op = iota
	opMovN
	opMovS
	opMovR
	opMovNK // n[a:a+c] = n[b:b+c]
	opLdiN  // n[a] = int64(b)
	opLdkN  // n[a] = nconst[b]
	opLdkS
	opLdkR
	opLdgN // n[a] = gn[b]
	opLdgS
	opLdgR
	opStgN // gn[a] = n[b]
	opStgS
	opStgR
	opLdxN // n[a] = the variable of the instance xn[b]
	opLdxS
	opLdxR
	opStxN // xn[a] = n[b]
	opStxS
	opStxR
	opLdoN // n[a] = r[b].n[c]
	opLdoS
	opLdoR
	opLdoNK // n[a:a+c>>16] = r[b].n[c&0xffff:]
	opStoN  // r[a].n[b] = n[c]
	opStoS
	opStoR
	opNew // r[a] = new object of types[b]

	opAddI
	opAddIK // n[a] = n[b] + c
	opMulIK // n[a] = n[b] * c
	opSubI
	opMulI
	opDivI
	opRemI
	opDivU
	opRemU
	opAndI
	opOrI
	opXorI
	opAndNotI
	opShlI // n[a] = n[b] << c
	opShrI // signed
	opShrU // unsigned
	opNegI
	opNotI // ^x
	opEqI
	opNeI
	opLtI
	opLeI
	opLtU
	opLeU
	// variable shift counts, which Go defines also from the width on
	opShlIV // n[a] = n[b] << n[c]
	opShrIV
	opShrUV

	// the 64 bit integers use all bits of their slot, opAndI to opAndNotI work for them as well
	opAddL
	opAddLK // n[a] = n[b] + c
	opSubL
	opMulL
	opDivL
	opRemL
	opDivUL
	opRemUL
	opShlL // n[a] = n[b] << c
	opShrL
	opShrUL
	opShlLV // n[a] = n[b] << n[c]
	opShrLV
	opShrULV
	opNegL
	opNotL
	opEqL
	opNeL
	opLtL
	opLeL
	opLtUL
	opLeUL
	opSxt32 // n[a] = n[b] as the int64 of an int32
	opZxt32 // n[a] = n[b] as the uint64 of a uint32

	opAddF
	opSubF
	opMulF
	opDivF
	opNegF
	opEqF
	opNeF
	opLtF
	opLeF
	opI2F
	opU2F
	opL2F
	opUL2F

	opNotB
	opIsNil // n[a] = r[b] == nil
	opEqR   // n[a] = r[b] == r[c], e.g. of pointers
	opNeR
	opEqV // aux[a]: n[dst.n] = the values of type t at src and off are equal
	opConcat
	opConcatN // s[a] = s[b] + ... + s[b+c-1]
	opEqS
	opNeS
	opLtS
	opLeS

	opJmp     // pc = a
	opLoop    // pc = a, a backward jump, which burns fuel
	opIncLoop // n[b] += c, then like opLoop
	opJNltLen // if !(n[b] < len(r[c])) { pc = a }
	opJmpT    // if n[a] != 0 { pc = b }
	opJmpF
	// fused comparisons, which jump, if the comparison of b and c fails, to a
	opJNltI
	opJNleI
	opJNeqI
	opJNneI
	opJNltF
	opJNleF
	opJEqIK // if n[b] == c { pc = a }
	opJNeIK // if n[b] != c { pc = a }
	opJNltL
	opJNleL
	opJNeqL
	opJNneL
	opJNltUL
	opJNleUL
	opJEqLK
	opJNeLK

	opCall        // calls[a]
	opCallNative  // calls[a]
	opCallNativeR // calls[a] of a native, which calls the program
	opCallHost    // calls[a]
	opCallValue   // calls[a] with the closure in r[b]
	opRet

	opLLen   // n[a] = len(r[b])
	opLGetN  // n[a] = r[b].n[n[c]] for an element of one scalar
	opLGetS  // s[a] = r[b].s[n[c]]
	opLGetR  // r[a] = r[b].r[n[c]]
	opLGet   // aux[a]: dst = element n[c] of r[b], without the check of the range
	opLGetOk // aux[a]: dst, ok = element n[c] of r[b]
	opLAppN  // append n[b] to r[a]
	opLAppS
	opLAppR
	opLApp      // aux[a]: append the element at src to r[b]
	opLNew      // r[a] = new list
	opLSet      // aux[a]: n[dst.n + el.n] = set element n[c] of r[b] to src
	opBox       // aux[a]: r[dst.r] = box of the value at src of type t
	opZeroR     // r[a] = nil
	opClosure   // closures[a]: r[dst] = a closure, which captures the slots
	opCallIface // calls[a]: the method of the interface value in r[b]
	opTypeIs    // n[a] = the box in r[b] holds a value of types[c]
	opView      // aux[a]: r[dst.r] = a pointer into the object of r[src.r] at off
	opEntry     // calls the entry point of entries[a] within the aspect
	// a range over a list of one scalar (gen.loopRange), aux[b]: the counter at src.n, the list at src.r, the length at
	// the start at off.n, the element at dst.n
	opRangeN    // if i < n && i < len { element = list[i] } else { pc = a }
	opIncRangeN // i++; if i < n && i < len { element = list[i]; pc = a, burns fuel like opLoop }
	opCover     // counters[a]++, only with a coverage
)
