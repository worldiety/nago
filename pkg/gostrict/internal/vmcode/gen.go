// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package vmcode

import (
	"fmt"
	"math"
)

// gen translates the IR of a function into register bytecode. The parameters and variables occupy the first
// slots of the frame, the temporaries the slots above them, and the arguments of a call the slots above the
// temporaries, where the frame of the callee begins.
type gen struct {
	c    *compiler
	f    *Func
	code []instr
	top  layout
	max  layout
	// jumps are the jumps to patch for each loop and block
	breaks map[stmt][]int
	conts  map[stmt][]int
}

func (g *gen) function() {
	f := g.f
	g.breaks, g.conts = map[stmt][]int{}, map[stmt][]int{}
	g.top = f.locals.max(f.params.l)
	g.max = g.top.max(f.results.l)
	g.stmts(f.body)
	g.emit(opRet, 0, 0, 0)
	f.frame = g.max
	f.code = g.code
}

func (g *gen) emit(op op, a, b, c int32) int {
	g.code = append(g.code, instr{op: op, a: a, b: b, c: c})
	return len(g.code) - 1
}

func (g *gen) pc() int32 {
	return int32(len(g.code))
}

func (g *gen) patch(at int, target int32) {
	g.code[at].a = target
}

func (g *gen) alloc(l layout) layout {
	at := g.top
	g.top = g.top.add(l)
	g.max = g.max.max(g.top)
	return at
}

func (g *gen) stmts(list []stmt) {
	for _, s := range list {
		saved := g.top
		g.stmt(s)
		g.top = saved
	}
}

func (g *gen) stmt(s stmt) {
	switch s := s.(type) {
	case *sExpr:
		g.expr(s.x)
	case *sAssign:
		g.assign(s)
	case *sIf:
		g.ifStmt(s)
	case *sLoop:
		g.loop(s)
	case *sBlock:
		g.stmts(s.body)
		for _, at := range g.breaks[s] {
			g.patch(at, g.pc())
		}
	case *sBreak:
		g.breaks[s.target] = append(g.breaks[s.target], g.emit(opJmp, 0, 0, 0))
	case *sContinue:
		g.conts[s.target] = append(g.conts[s.target], g.emit(opJmp, 0, 0, 0))
	case *sCover:
		g.emit(opCover, s.i, 0, 0)
	case *sReturn:
		g.ret(s)
	default:
		panic(fmt.Sprintf("vm: statement %T", s))
	}
}

func (g *gen) ifStmt(s *sIf) {
	toElse := g.condJump(s.cond, false)
	g.stmts(s.then)
	if len(s.els) == 0 {
		g.patchAll(toElse, g.pc())
		return
	}
	toEnd := g.emit(opJmp, 0, 0, 0)
	g.patchAll(toElse, g.pc())
	g.stmts(s.els)
	g.patch(toEnd, g.pc())
}

// target tells, whether a jump, which is patched already, leads to pc, so that the instruction before pc must stay.
func (g *gen) target(pc int) bool {
	for _, in := range g.code {
		switch in.op {
		case opJmp, opJmpT, opJmpF, opJNltI, opJNleI, opJNeqI, opJNneI, opJNltF, opJNleF, opJEqIK, opJNeIK, opJNltLen, opJNltL, opJNleL, opJNeqL, opJNneL, opJNltUL, opJNleUL, opJEqLK, opJNeLK, opRangeN, opIncRangeN:
			if int(in.a) == pc {
				return true
			}
		}
	}
	return false
}

func (g *gen) patchAll(at []int, target int32) {
	for _, a := range at {
		g.patch(a, target)
	}
}

func (g *gen) loop(s *sLoop) {
	if v := rangeElem(s); v != nil {
		g.loopRange(s, v)
		return
	}
	start := g.pc()
	var exits []int
	if s.cond != nil {
		exits = g.condJump(s.cond, false)
	}
	g.stmts(s.body)
	g.patchAll(g.conts[s], g.pc())
	g.stmts(s.post)
	if last := len(g.code) - 1; last >= 0 && g.code[last].op == opAddIK && g.code[last].a == g.code[last].b && !g.target(last+1) {
		in := g.code[last]
		g.code[last] = instr{op: opIncLoop, a: start, b: in.a, c: in.c}
	} else {
		g.emit(opLoop, start, 0, 0)
	}
	g.patchAll(exits, g.pc())
	g.patchAll(g.breaks[s], g.pc())
}

// rangeElem returns the variable of the element of a range over a list of one scalar, a number or a bool in one slot of
// the bank n, whose body begins with the assignment of the element to a variable of the frame, which no closure
// captures; else nil, and the loop stays as it is (R-DEC-SCRIPT-GS-RANGE).
func rangeElem(s *sLoop) *local {
	if s.rl == nil || len(s.body) == 0 {
		return nil
	}
	a, ok := s.body[0].(*sAssign)
	if !ok || len(a.lhs) != 1 || len(a.rhs) != 1 {
		return nil
	}
	lv, ok := a.lhs[0].(*lLocal)
	if !ok || lv.v.cell != nil || lv.off != (layout{}) {
		return nil
	}
	lg, ok := a.rhs[0].(*eListGet)
	if !ok || !lg.unchecked {
		return nil
	}
	ll, ok := lg.l.(*eLocal)
	if !ok || ll.v != s.rl.lst || ll.off != (layout{}) {
		return nil
	}
	li, ok := lg.i.(*eLocal)
	if !ok || li.v != s.rl.i || li.off != (layout{}) {
		return nil
	}
	if bank, ok := lg.t.single(); !ok || bank != bankN {
		return nil
	}
	if bank, ok := lv.t.single(); !ok || bank != bankN {
		return nil
	}
	return lv.v
}

// loopRange emits a range over a list of one scalar with fused instructions (R-DEC-SCRIPT-GS-RANGE): opRangeN before the
// first round tests the counter against the length at the start and the length of the list and loads the element,
// opIncRangeN after every round counts, tests and loads in one instruction and jumps back. The body is the loop body
// without its first statement, the assignment of the element. A round burns fuel like opLoop; the test, which ends the
// loop, does not, so that a finished loop burns one unit less than before.
func (g *gen) loopRange(s *sLoop, v *local) {
	rl := s.rl
	ax := g.aux(aux{dst: layout{n: v.at.n}, src: layout{n: rl.i.at.n, r: rl.lst.at.r}, off: layout{n: rl.n.at.n}})
	exit := g.emit(opRangeN, 0, ax, 0)
	body := g.pc()
	g.stmts(s.body[1:])
	g.patchAll(g.conts[s], g.pc())
	g.emit(opIncRangeN, body, ax, 0)
	g.patch(exit, g.pc())
	g.patchAll(g.breaks[s], g.pc())
}

// condJump emits the jumps, which are taken, if cond is the given value, and returns them for patching.
func (g *gen) condJump(cond expr, when bool) []int {
	switch e := cond.(type) {
	case *eUnary:
		if e.op == opNotB {
			return g.condJump(e.x, !when)
		}
	case *eAndOr:
		// a && b jumps, if false, when a or b is false; if true, when both are true
		if e.and != when {
			a := g.condJump(e.x, when)
			return append(a, g.condJump(e.y, when)...)
		}
		skip := g.condJump(e.x, !when)
		res := g.condJump(e.y, when)
		g.patchAll(skip, g.pc())
		return res
	case *eBinary:
		if c, ok := e.y.(*eConst); ok && !e.swap && (e.op == opEqI || e.op == opNeI || e.op == opEqL || e.op == opNeL) && int64(int32(c.n)) == int64(c.n) {
			// a comparison with a small constant: jump if equal, or not
			eq := (e.op == opEqI || e.op == opEqL) == when
			saved := g.top
			x := g.expr(e.x)
			g.top = saved
			op := opJNeIK
			switch {
			case eq && (e.op == opEqI || e.op == opNeI):
				op = opJEqIK
			case eq:
				op = opJEqLK
			case e.op == opEqL || e.op == opNeL:
				op = opJNeLK
			}
			return []int{g.emit(op, 0, x.n, int32(c.n))}
		}
		if n, ok := e.y.(*eNative); ok && !when && !e.swap && e.op == opLtI && n.nat.name == "List.Len" {
			saved := g.top
			i, l := g.expr(e.x), g.expr(n.args[0])
			g.top = saved
			return []int{g.emit(opJNltLen, 0, i.n, l.r)}
		}
		if !when {
			if fused, ok := fusedJump[e.op]; ok {
				saved := g.top
				x, y := g.expr(e.x), g.expr(e.y)
				g.top = saved
				a, b := x.n, y.n
				if e.swap {
					a, b = b, a
				}
				return []int{g.emit(fused, 0, a, b)}
			}
		}
	case *eConst:
		if (e.n != 0) == when {
			return []int{g.emit(opJmp, 0, 0, 0)}
		}
		return nil
	}
	saved := g.top
	v := g.expr(cond)
	g.top = saved
	if when {
		return []int{g.emit(opJmpT, 0, v.n, 0)}
	}
	return []int{g.emit(opJmpF, 0, v.n, 0)}
}

var fusedJump = map[op]op{opLtI: opJNltI, opLeI: opJNleI, opEqI: opJNeqI, opNeI: opJNneI, opLtF: opJNltF, opLeF: opJNleF,
	opLtL: opJNltL, opLeL: opJNleL, opEqL: opJNeqL, opNeL: opJNneL, opLtUL: opJNltUL, opLeUL: opJNleUL}

func (g *gen) ret(s *sReturn) {
	res := g.f.results
	if len(s.vals) == 1 && (res.kind == kTuple || !hazard(s.vals[0], res) || g.safeStruct(s.vals[0])) {
		if _, ok := s.vals[0].(*eStruct); ok {
			// the temporaries of a later field must not overwrite an earlier one
			saved := g.top
			g.top = g.top.max(res.l)
			g.max = g.max.max(g.top)
			defer func() { g.top = saved }()
		}
		g.exprTo(s.vals[0], layout{})
		g.emit(opRet, 0, 0, 0)
		return
	}
	var at []layout
	for _, v := range s.vals {
		t := g.alloc(v.typ().l)
		g.exprTo(v, t)
		at = append(at, t)
	}
	for i, v := range s.vals {
		off := layout{}
		if res.kind == kTuple {
			off = res.offs[i]
		}
		g.move(off, at[i], v.typ().l)
	}
	g.emit(opRet, 0, 0, 0)
}

// safeStruct tells, whether a struct may be written into the slots of the results of the function field by field:
// no field reads a variable, whose slots an earlier field has written, e.g. a parameter.
func (g *gen) safeStruct(x expr) bool {
	st, ok := x.(*eStruct)
	if !ok || st.t.kind != kStruct {
		return false
	}
	var written []layout // the slots, which are written, as pairs of start and end
	overlaps := func(v *local) bool {
		for i := 0; i < len(written); i += 2 {
			from, to := written[i], written[i+1]
			at, end := v.at, v.at.add(v.t.l)
			if (at.n < to.n && from.n < end.n) || (at.s < to.s && from.s < end.s) || (at.r < to.r && from.r < end.r) {
				return false
			}
		}
		return true
	}
	for _, i := range st.order {
		f := st.fields[i]
		if hazard(f, f.typ()) {
			return false
		}
		safe := true
		walk(f, func(e expr) {
			if l, ok := e.(*eLocal); ok && !overlaps(l.v) {
				safe = false
			}
		})
		if !safe {
			return false
		}
		off := st.t.fields[i].off
		written = append(written, off, off.add(f.typ().l))
	}
	return true
}

// hazard tells, whether evaluating x into slots may write them, before x has read all its operands, e.g. a
// struct, which is written field by field, or a && b, which writes a first. Then x must not be evaluated into the
// slots of a variable, which it reads.
func hazard(x expr, res *tinfo) bool {
	switch x := x.(type) {
	case *eConst, *eLocal, *eGlobal, *eCall, *eNative, *eHost, *eCallValue, *eBinary, *eUnary, *eFunc, *eClosure, *eBox, *eNew, *eListGet, *eCallIface, *eTypeIs, *eView:
		return false
	case *eLoad:
		return x.t.l.size() > 1
	case *eLet:
		return hazard(x.x, res)
	}
	return true
}

func (g *gen) assign(s *sAssign) {
	if len(s.lhs) == 1 && len(s.rhs) == 1 {
		switch lv := s.lhs[0].(type) {
		case *lLocal:
			if hazard(s.rhs[0], lv.t) && mentions(s.rhs[0], lv.v) {
				v := g.expr(s.rhs[0])
				g.move(lv.v.at.add(lv.off), v, lv.t.l)
				return
			}
			g.exprTo(s.rhs[0], lv.v.at.add(lv.off))
			return
		}
	}
	// the pointers of the targets, then the values, then the assignments
	ptrs := make([]layout, len(s.lhs))
	for i, lv := range s.lhs {
		if st, ok := lv.(*lStore); ok {
			ptrs[i] = g.expr(st.p)
		}
	}
	var vals []layout
	if len(s.rhs) == 1 && len(s.lhs) > 1 {
		t := s.rhs[0].typ()
		v := g.expr(s.rhs[0])
		for i := range s.lhs {
			vals = append(vals, v.add(t.offs[i]))
		}
	} else {
		for _, x := range s.rhs {
			if len(s.rhs) == 1 {
				vals = append(vals, g.expr(x))
				continue
			}
			t := g.alloc(x.typ().l)
			g.exprTo(x, t)
			vals = append(vals, t)
		}
	}
	for i, lv := range s.lhs {
		g.store(lv, ptrs[i], vals[i])
	}
}

// store writes the value at src into the target.
func (g *gen) store(lv lval, ptr, src layout) {
	switch lv := lv.(type) {
	case *lLocal:
		g.move(lv.v.at.add(lv.off), src, lv.t.l)
	case *lGlobal:
		l, off := lv.t.l, lv.g.off.add(lv.off)
		stN, stS, stR := opStgN, opStgS, opStgR
		if lv.g.inst {
			stN, stS, stR = opStxN, opStxS, opStxR
		}
		for i := range l.n {
			g.emit(stN, off.n+i, src.n+i, 0)
		}
		for i := range l.s {
			g.emit(stS, off.s+i, src.s+i, 0)
		}
		for i := range l.r {
			g.emit(stR, off.r+i, src.r+i, 0)
		}
	case *lStore:
		l := lv.t.l
		for i := range l.n {
			g.emit(opStoN, ptr.r, lv.off.n+i, src.n+i)
		}
		for i := range l.s {
			g.emit(opStoS, ptr.r, lv.off.s+i, src.s+i)
		}
		for i := range l.r {
			g.emit(opStoR, ptr.r, lv.off.r+i, src.r+i)
		}
	case *lDiscard:
	}
}

// mentions tells, whether x reads the variable v.
func mentions(x expr, v *local) bool {
	found := false
	walk(x, func(e expr) {
		if l, ok := e.(*eLocal); ok && l.v == v {
			found = true
		}
	})
	return found
}

func walk(x expr, f func(expr)) {
	f(x)
	switch x := x.(type) {
	case *eField:
		walk(x.x, f)
	case *eLoad:
		walk(x.p, f)
	case *eUnary:
		walk(x.x, f)
	case *eBinary:
		walk(x.x, f)
		walk(x.y, f)
	case *eAndOr:
		walk(x.x, f)
		walk(x.y, f)
	case *eCall:
		for _, a := range x.args {
			walk(a, f)
		}
	case *eCallValue:
		walk(x.f, f)
		for _, a := range x.args {
			walk(a, f)
		}
	case *eNative:
		for _, a := range x.args {
			walk(a, f)
		}
	case *eHost:
		for _, a := range x.args {
			walk(a, f)
		}
	case *eStruct:
		for _, a := range x.fields {
			walk(a, f)
		}
	case *eNew:
		walk(x.x, f)
	case *eLet:
		for _, v := range x.vals {
			walk(v, f)
		}
		walk(x.x, f)
	case *eCallIface:
		walk(x.x, f)
		for _, a := range x.args {
			walk(a, f)
		}
	case *eTypeIs:
		walk(x.x, f)
	case *eView:
		walk(x.p, f)
	case *eClosure:
		for _, a := range x.caps {
			walk(a, f)
		}
	case *eBox:
		walk(x.x, f)
	case *eListOf:
		for _, a := range x.elems {
			walk(a, f)
		}
	case *eListGet:
		walk(x.l, f)
		walk(x.i, f)
	case *eTupleAt:
		walk(x.x, f)
	case *eListAppend:
		walk(x.l, f)
		for _, a := range x.elems {
			walk(a, f)
		}
	}
}

// move copies the slots of a value.
func (g *gen) move(dst, src layout, l layout) {
	if dst == src {
		return
	}
	if l.n > 1 && (dst.n+l.n <= src.n || src.n+l.n <= dst.n) {
		g.emit(opMovNK, dst.n, src.n, l.n)
	} else {
		for i := range l.n {
			g.emit(opMovN, dst.n+i, src.n+i, 0)
		}
	}
	for i := range l.s {
		g.emit(opMovS, dst.s+i, src.s+i, 0)
	}
	for i := range l.r {
		g.emit(opMovR, dst.r+i, src.r+i, 0)
	}
}

// expr evaluates x and returns its slots: those of a variable, or temporaries.
func (g *gen) expr(x expr) layout {
	switch e := x.(type) {
	case *eLocal:
		return e.v.at.add(e.off)
	case *eNative:
		if e.nat.inline != nil {
			break
		}
		base := g.call(e)
		g.top = base.add(x.typ().l).max(g.top)
		return base
	case *eCall, *eHost, *eCallValue, *eCallIface:
		base := g.call(e)
		g.top = base.add(x.typ().l).max(g.top)
		return base
	case *eTupleAt:
		v := g.expr(e.x)
		return v.add(e.x.typ().offs[e.i])
	case *eField:
		if _, ok := e.x.(*eLocal); ok {
			return g.expr(e.x).add(e.off)
		}
	}
	dst := g.alloc(x.typ().l)
	g.exprTo(x, dst)
	return dst
}

// exprTo evaluates x into the slots at dst.
func (g *gen) exprTo(x expr, dst layout) {
	saved := g.top
	defer func() { g.top = saved }()
	switch e := x.(type) {
	case *eConst:
		g.constant(e, dst)
	case *eLocal:
		g.move(dst, e.v.at.add(e.off), e.t.l)
	case *eGlobal:
		l, off := e.t.l, e.g.off.add(e.off)
		ldN, ldS, ldR := opLdgN, opLdgS, opLdgR
		if e.g.inst {
			ldN, ldS, ldR = opLdxN, opLdxS, opLdxR
		}
		for i := range l.n {
			g.emit(ldN, dst.n+i, off.n+i, 0)
		}
		for i := range l.s {
			g.emit(ldS, dst.s+i, off.s+i, 0)
		}
		for i := range l.r {
			g.emit(ldR, dst.r+i, off.r+i, 0)
		}
	case *eField:
		v := g.expr(e.x)
		g.move(dst, v.add(e.off), e.t.l)
	case *eTupleAt:
		v := g.expr(e.x)
		g.move(dst, v.add(e.x.typ().offs[e.i]), e.t.l)
	case *eLet:
		for i, v := range e.vars {
			g.exprTo(e.vals[i], v.at)
		}
		g.exprTo(e.x, dst)
	case *eCallIface:
		base := g.call(e)
		g.move(dst, base, x.typ().l)
	case *eTypeIs:
		v := g.expr(e.x)
		g.emit(opTypeIs, dst.n, v.r, g.c.typeIndex(e.v))
	case *eView:
		p := g.expr(e.p)
		g.emit(opView, g.aux(aux{t: e.t.elem, dst: dst, src: p, off: e.off}), 0, 0)
	case *eLoad:
		p := g.expr(e.p)
		l := e.t.l
		if l.n > 1 && e.off.n < 1<<16 {
			g.emit(opLdoNK, dst.n, p.r, e.off.n|l.n<<16)
		} else {
			for i := range l.n {
				g.emit(opLdoN, dst.n+i, p.r, e.off.n+i)
			}
		}
		for i := range l.s {
			g.emit(opLdoS, dst.s+i, p.r, e.off.s+i)
		}
		for i := range l.r {
			g.emit(opLdoR, dst.r+i, p.r, e.off.r+i)
		}
	case *eUnary:
		v := g.expr(e.x)
		switch e.op {
		case opIsNil:
			g.emit(opIsNil, dst.n, v.r, 0)
		default:
			g.emit(e.op, dst.n, v.n, 0)
		}
	case *eBinary:
		g.binary(e, dst)
	case *eAndOr:
		// the jumps of the conditions decide the value
		falses := g.condJump(e, false)
		g.emit(opLdiN, dst.n, 1, 0)
		end := g.emit(opJmp, 0, 0, 0)
		g.patchAll(falses, g.pc())
		g.emit(opLdiN, dst.n, 0, 0)
		g.patch(end, g.pc())
	case *eNative:
		if e.nat.inline != nil {
			var args []layout
			for _, a := range e.args {
				args = append(args, g.expr(a))
			}
			e.nat.inline(g, dst, args)
			return
		}
		base := g.call(e)
		g.move(dst, base, x.typ().l)
	case *eCall, *eHost, *eCallValue:
		base := g.call(e)
		g.move(dst, base, x.typ().l)
	case *eListAppend:
		lst := g.expr(e.l)
		for _, el := range e.elems {
			saved := g.top
			g.appendElem(lst.r, e.l.typ().elem, g.expr(el))
			g.top = saved
		}
	case *eStruct:
		if e.t.kind == kShared {
			obj := g.alloc(layout{r: 1})
			g.newObject(obj.r, e.t)
			g.fill(obj.r, e)
			g.move(dst, obj, e.t.l)
			return
		}
		for _, i := range e.order {
			g.exprTo(e.fields[i], dst.add(e.t.fields[i].off))
		}
	case *eNew:
		obj := g.alloc(layout{r: 1})
		g.newObject(obj.r, e.t.elem)
		if st, ok := e.x.(*eStruct); ok {
			g.fill(obj.r, st)
		} else {
			v := g.expr(e.x)
			g.store(&lStore{t: e.t.elem}, obj, v)
		}
		g.move(dst, obj, e.t.l)
	case *eFunc:
		g.emit(opLdkR, dst.r, g.c.rconst(e.fn.closure), 0)
	case *eClosure:
		site := closureSite{fn: e.fn, dst: dst.r}
		for _, c := range e.caps {
			site.caps = append(site.caps, g.expr(c))
		}
		g.f.closures = append(g.f.closures, site)
		g.emit(opClosure, int32(len(g.f.closures)-1), 0, 0)
	case *eBox:
		v := g.expr(e.x)
		g.emit(opBox, g.aux(aux{t: e.v, dst: dst, src: v}), 0, 0)
	case *eListOf:
		lst := g.alloc(layout{r: 1})
		g.emit(opLNew, lst.r, 0, 0)
		for _, el := range e.elems {
			g.appendElem(lst.r, e.t.elem, g.expr(el))
		}
		g.move(dst, lst, e.t.l)
	case *eListGet:
		lst, i := g.expr(e.l), g.expr(e.i)
		if bank, ok := e.t.single(); ok {
			switch bank {
			case bankN:
				g.emit(opLGetN, dst.n, lst.r, i.n)
			case bankS:
				g.emit(opLGetS, dst.s, lst.r, i.n)
			case bankR:
				g.emit(opLGetR, dst.r, lst.r, i.n)
			}
			return
		}
		g.emit(opLGet, g.aux(aux{t: e.t, dst: dst, src: layout{n: i.n, r: lst.r}}), 0, 0)
	default:
		panic(fmt.Sprintf("vm: expression %T", x))
	}
}

// fill evaluates the fields of a struct into the object in r[obj].
func (g *gen) fill(obj int32, e *eStruct) {
	for _, i := range e.order {
		saved := g.top
		v := g.expr(e.fields[i])
		g.store(&lStore{t: e.fields[i].typ(), off: e.t.fields[i].off}, layout{r: obj}, v)
		g.top = saved
	}
}

func (g *gen) newObject(dst int32, t *tinfo) {
	g.emit(opNew, dst, g.c.typeIndex(t), 0)
}

func (g *gen) appendElem(lst int32, t *tinfo, v layout) {
	if bank, ok := t.single(); ok {
		switch bank {
		case bankN:
			g.emit(opLAppN, lst, v.n, 0)
		case bankS:
			g.emit(opLAppS, lst, v.s, 0)
		case bankR:
			g.emit(opLAppR, lst, v.r, 0)
		}
		return
	}
	g.emit(opLApp, g.aux(aux{t: t, dst: layout{r: lst}, src: v}), 0, 0)
}

func (g *gen) aux(a aux) int32 {
	g.f.aux = append(g.f.aux, a)
	return int32(len(g.f.aux) - 1)
}

func (g *gen) constant(e *eConst, dst layout) {
	switch {
	case e.t.l.n == 1:
		if v := int64(e.n); v >= math.MinInt32 && v <= math.MaxInt32 {
			g.emit(opLdiN, dst.n, int32(v), 0)
			return
		}
		g.emit(opLdkN, dst.n, g.c.nconst(e.n), 0)
	case e.t.l.s == 1:
		g.emit(opLdkS, dst.s, g.c.sconst(e.s), 0)
	case e.t.l.r == 1:
		if e.r != nil {
			g.emit(opLdkR, dst.r, g.c.rconst(e.r), 0)
			return
		}
		g.emit(opZeroR, dst.r, 0, 0)
	default:
		panic("vm: constant of " + e.t.String())
	}
}

func (g *gen) binary(e *eBinary, dst layout) {
	if e.op == opConcat {
		if parts := concatParts(e); len(parts) > 2 {
			// a + b + c concatenates once, without the strings in between
			at := g.alloc(layout{s: int32(len(parts))})
			for i, p := range parts {
				g.exprTo(p, at.add(layout{s: int32(i)}))
			}
			g.emit(opConcatN, dst.s, at.s, int32(len(parts)))
			return
		}
	}
	x := g.expr(e.x)
	if e.imm {
		g.emit(e.op, dst.n, x.n, int32(e.y.(*eConst).n))
		return
	}
	if c, ok := e.y.(*eConst); ok && !e.swap && int64(int32(c.n)) == int64(c.n) {
		switch e.op {
		case opAddI:
			g.emit(opAddIK, dst.n, x.n, int32(c.n))
			return
		case opSubI:
			g.emit(opAddIK, dst.n, x.n, -int32(c.n))
			return
		case opMulI:
			g.emit(opMulIK, dst.n, x.n, int32(c.n))
			return
		case opAddL:
			g.emit(opAddLK, dst.n, x.n, int32(c.n))
			return
		case opSubL:
			if c.n != 1<<63 && int32(c.n) != math.MinInt32 {
				g.emit(opAddLK, dst.n, x.n, -int32(c.n))
				return
			}
		}
	}
	y := g.expr(e.y)
	if e.swap {
		x, y = y, x
	}
	switch e.op {
	case opEqV:
		g.emit(opEqV, g.aux(aux{t: e.x.typ(), dst: dst, src: x, off: y}), 0, 0)
	case opEqR, opNeR:
		g.emit(e.op, dst.n, x.r, y.r)
	case opConcat:
		g.emit(opConcat, dst.s, x.s, y.s)
	case opEqS, opNeS, opLtS, opLeS:
		g.emit(e.op, dst.n, x.s, y.s)
	default:
		g.emit(e.op, dst.n, x.n, y.n)
	}
}

// concatParts returns the operands of a chain of concatenations in their order.
func concatParts(e expr) []expr {
	b, ok := e.(*eBinary)
	if !ok || b.op != opConcat {
		return []expr{e}
	}
	return append(concatParts(b.x), concatParts(b.y)...)
}

// call evaluates the arguments into the slots above the temporaries, calls the function and returns the slots of
// its results, which the callee writes over its arguments.
func (g *gen) call(x expr) layout {
	var args []expr
	var site callSite
	var op op
	var params *tinfo
	var fnReg layout
	switch e := x.(type) {
	case *eCall:
		args, site.fn, op, params = e.args, e.fn, opCall, e.fn.params
	case *eNative:
		args, site.nat, op, params = e.args, e.nat, opCallNative, e.params
		if e.nat.reenters {
			op = opCallNativeR
		}
	case *eHost:
		args, site.ext, site.site, op = e.args, e.ext, e.site, opCallHost
		params = tuple(e.ext.params...)
	case *eCallValue:
		// the function value is evaluated before the arguments
		fnReg = g.expr(e.f)
		args, op = e.args, opCallValue
		var ps []*tinfo
		for _, a := range e.args {
			ps = append(ps, a.typ())
		}
		params = tuple(ps...)
	case *eCallIface:
		// the arguments are evaluated into temporaries, the machine copies them behind the receiver
		fnReg = g.expr(e.x)
		var ps []*tinfo
		for _, a := range e.args {
			ps = append(ps, a.typ())
		}
		pt := tuple(ps...)
		at := g.alloc(pt.l)
		for i, a := range e.args {
			off := layout{}
			if pt.kind == kTuple {
				off = pt.offs[i]
			}
			g.exprTo(a, at.add(off))
		}
		site.method, site.args, site.argsL, site.site = e.method, at, pt.l, e.site
		site.base = g.top
		g.alloc(x.typ().l)
		g.f.calls = append(g.f.calls, site)
		g.emit(opCallIface, int32(len(g.f.calls)-1), fnReg.r, 0)
		return site.base
	}
	base := g.top
	site.base = base
	g.alloc(params.l.max(x.typ().l))
	for i, a := range args {
		off := layout{}
		if params.kind == kTuple {
			off = params.offs[i]
		}
		g.exprTo(a, base.add(off))
	}
	g.f.calls = append(g.f.calls, site)
	g.emit(op, int32(len(g.f.calls)-1), fnReg.r, 0)
	return base
}
