// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package vmcode

import (
	"go/ast"
	"go/token"
)

// Counted returns the statement of a list of statements, which a coverage counts: the statement itself, the one behind
// its labels, or nil for a block and a case, whose own statements count, an empty statement and a declaration without
// code.
func Counted(s ast.Stmt) ast.Stmt {
	for {
		l, ok := s.(*ast.LabeledStmt)
		if !ok {
			break
		}
		s = l.Stmt
	}
	switch s := s.(type) {
	case *ast.BlockStmt, *ast.EmptyStmt, *ast.CaseClause, *ast.CommClause:
		return nil
	case *ast.DeclStmt:
		if g, ok := s.Decl.(*ast.GenDecl); !ok || g.Tok != token.VAR {
			return nil
		}
	}
	return s
}

// cover emits the counter of the statement s of a list, if the program is compiled with a coverage.
func (l *fnLower) cover(s ast.Stmt) {
	if l.c.src.Counter == nil {
		return
	}
	s = Counted(s)
	if s == nil {
		return
	}
	n := l.c.src.Counter(s.Pos())
	if n == nil {
		return
	}
	i, ok := l.c.counters[n]
	if !ok {
		i = int32(len(l.c.out.counters))
		l.c.counters[n] = i
		l.c.out.counters = append(l.c.out.counters, n)
	}
	l.emit(&sCover{i: i})
}

// FlushCounts adds the runs of the statements since the last time to the counters of the coverage. The machine counts
// without synchronization, because an atomic counter doubles the time of a tight loop.
func (m *Machine) FlushCounts() {
	for i, n := range m.counts {
		if n != 0 {
			m.prog.counters[i].Add(n)
			m.counts[i] = 0
		}
	}
}

// sCover counts one run of the statement behind it.
type sCover struct {
	i int32
}
