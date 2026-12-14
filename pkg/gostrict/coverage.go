// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package gostrict

import (
	"cmp"
	"go/ast"
	"go/token"
	"slices"
	"sync"
	"sync/atomic"

	"go.wdy.de/nago/pkg/gostrict/internal/vmcode"
)

// Coverage counts, how often the statements of programs run in the interpreter of package engine/vm, e.g. for the
// tests of a host. A program counts with [Program.Coverage], which must be set before it is translated; the other
// engines do not count. A program without a coverage contains no code to count, so it costs nothing. Several programs
// may share a coverage, also concurrently: a statement is known by its file and position, so the same file in two
// programs counts once, and a generic function counts all its instances together.
//
// A statement counts, if it is in a list of statements, e.g. the body of a function, a branch or a case. The block
// itself, a label, an else if and a declaration of constants or types do not count. The sum of the statements does not
// depend on what runs, see [Coverage.Add].
type Coverage struct {
	// Covers tells by the import path, whether the statements of a package count. If nil, those of every package in the
	// subset count.
	Covers func(path string) bool

	mu    sync.Mutex
	stmts map[stmtKey]*coveredStmt
	// added is the last program of Add, so that translating it for each of its entry points adds its statements once
	added *Program
}

type stmtKey struct {
	file      string
	line, col int
}

type coveredStmt struct {
	endLine, endCol int
	count           atomic.Uint64
}

// Statement is a statement of a [Coverage] with the position in its file, e.g. example.com/app/main.go, where lines and
// columns begin with 1 and the column counts bytes. A statement with a body, e.g. an if or a function literal, ends with
// the begin of the body, whose statements count themselves.
type Statement struct {
	File            string
	Line, Col       int
	EndLine, EndCol int
	// Count tells, how often the statement has begun in the calls of the host, which have ended.
	Count uint64
}

// Add adds the statements of all functions of the covered packages of the program, also of those, which no entry point
// reaches. Translating a program with the coverage adds them too, so Add is needed only for a program, which does not run.
func (c *Coverage) Add(prog *Program) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.added == prog {
		return
	}
	c.added = prog
	for _, p := range prog.Packages {
		if p.Kind != KindUser || c.Covers != nil && !c.Covers(p.Path) {
			continue
		}
		for _, f := range p.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.BlockStmt:
					c.add(prog, n.List)
				case *ast.CaseClause:
					c.add(prog, n.Body)
				}
				return true
			})
		}
	}
}

func (c *Coverage) add(prog *Program, list []ast.Stmt) {
	for _, s := range list {
		if s = vmcode.Counted(s); s == nil {
			continue
		}
		k := prog.stmtKey(s.Pos())
		if c.stmts[k] != nil {
			continue
		}
		if c.stmts == nil {
			c.stmts = map[stmtKey]*coveredStmt{}
		}
		end := prog.Fset.Position(stmtEnd(s))
		c.stmts[k] = &coveredStmt{endLine: end.Line, endCol: end.Column}
	}
}

// counter returns the counter of the statement at the position, or nil for one, which does not count.
func (c *Coverage) counter(prog *Program, pos token.Pos) *atomic.Uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.stmts[prog.stmtKey(pos)]; s != nil {
		return &s.count
	}
	return nil
}

// Statements returns the statements so far, sorted by file and position.
func (c *Coverage) Statements() []Statement {
	c.mu.Lock()
	defer c.mu.Unlock()
	res := make([]Statement, 0, len(c.stmts))
	for k, s := range c.stmts {
		res = append(res, Statement{File: k.file, Line: k.line, Col: k.col, EndLine: s.endLine, EndCol: s.endCol, Count: s.count.Load()})
	}
	slices.SortFunc(res, func(a, b Statement) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Col, b.Col))
	})
	return res
}

// stmtKey returns the key of the statement at the position, whose file has its import path and name like in
// [Bundle.Positions].
func (p *Program) stmtKey(pos token.Pos) stmtKey {
	at := p.Fset.Position(pos)
	if name := p.importNames[at.Filename]; name != "" {
		at.Filename = name
	}
	return stmtKey{file: at.Filename, line: at.Line, col: at.Column}
}

// stmtEnd returns the end of the statement or the begin of its body or of the first function literal in it.
func stmtEnd(s ast.Stmt) token.Pos {
	switch s := s.(type) {
	case *ast.IfStmt:
		return s.Body.Lbrace
	case *ast.ForStmt:
		return s.Body.Lbrace
	case *ast.RangeStmt:
		return s.Body.Lbrace
	case *ast.SwitchStmt:
		return s.Body.Lbrace
	case *ast.TypeSwitchStmt:
		return s.Body.Lbrace
	}
	end := s.End()
	ast.Inspect(s, func(n ast.Node) bool {
		if f, ok := n.(*ast.FuncLit); ok {
			end = min(end, f.Body.Lbrace)
			return false
		}
		return true
	})
	return end
}
