// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package gostrict_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.wdy.de/nago/pkg/gostrict"
	"go.wdy.de/nago/pkg/gostrict/engine/vm"
)

const coverageMain = `package main

import "example.com/app/lib"

type kind int32

const limit = 3

func Run(n int32) int32 {
	const twice = 2
	var sum int32
	for i := int32(0); i < n; i++ {
		if i == limit {
			continue
		} else if i > limit {
			sum += twice
		} else {
			sum++
		}
	}
	switch {
	case n > 100:
		sum = 0
	case n > 1:
		{
			sum++
		}
	default:
		return lib.Twice(sum)
	}
	add := func(x int32) int32 {
		return x + 1
	}
	return add(lib.Twice(sum))
}

func Unused() string {
	return "nie"
}
`

const coverageLib = `package lib

func Twice[T int32 | float64](x T) T {
	return x + x
}

func never() int32 {
	return 1
}
`

type coverageAspect struct{}

func (coverageAspect) Enter(string) error { return nil }
func (coverageAspect) Exit(string, error) {}

func coverageProgram(t *testing.T) *gostrict.Program {
	t.Helper()
	prog, err := gostrict.LoadRoots([]string{"example.com/app"}, gostrict.Module{Path: "example.com/app", FS: fstest.MapFS{
		"main.go":    {Data: []byte(coverageMain)},
		"lib/lib.go": {Data: []byte(coverageLib)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if d := gostrict.Check(prog); len(d) > 0 {
		t.Fatal(d.Text())
	}
	return prog
}

func runCoverage(t *testing.T, prog *gostrict.Program, n int32) any {
	t.Helper()
	b, d := gostrict.EmitEntries(prog, "example.com/app.Run")
	if len(d) > 0 {
		t.Fatal(d.Text())
	}
	in, err := new(vm.Engine).Load(context.Background(), b, gostrict.Funcs{}.WithAspect(coverageAspect{}))
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	res, err := in.Call(context.Background(), "example.com/app.Run", n)
	if err != nil {
		t.Fatal(err)
	}
	return res[0]
}

// countsByLine returns the counts like „main.go:12 5“.
func countsByLine(c *gostrict.Coverage) []string {
	var res []string
	for _, s := range c.Statements() {
		res = append(res, fmt.Sprintf("%s:%d %d", s.File[strings.LastIndex(s.File, "/")+1:], s.Line, s.Count))
	}
	return res
}

func TestCoverageCounts(t *testing.T) {
	// the lines with a statement: without the constants, the else if and the block
	lines := []string{"main.go:11", "main.go:12", "main.go:13", "main.go:14", "main.go:16", "main.go:18", "main.go:21", "main.go:23", "main.go:26", "main.go:29", "main.go:31", "main.go:32", "main.go:34", "main.go:38"}
	lib := []string{"lib.go:4", "lib.go:8"}
	for _, tc := range []struct {
		n    int32
		main []uint64
		lib  []uint64
	}{
		{n: 5, main: []uint64{1, 1, 5, 1, 1, 3, 1, 0, 1, 0, 1, 1, 1, 0}, lib: []uint64{1, 0}},
		{n: 1, main: []uint64{1, 1, 1, 0, 0, 1, 1, 0, 0, 1, 0, 0, 0, 0}, lib: []uint64{1, 0}},
		{n: 0, main: []uint64{1, 1, 0, 0, 0, 0, 1, 0, 0, 1, 0, 0, 0, 0}, lib: []uint64{1, 0}},
	} {
		t.Run(fmt.Sprint(tc.n), func(t *testing.T) {
			var want []string
			for i, l := range lib {
				want = append(want, fmt.Sprintf("%s %d", l, tc.lib[i]))
			}
			for i, l := range lines {
				want = append(want, fmt.Sprintf("%s %d", l, tc.main[i]))
			}
			prog := coverageProgram(t)
			plain := runCoverage(t, prog, tc.n)
			prog = coverageProgram(t)
			prog.Coverage = &gostrict.Coverage{}
			if got := runCoverage(t, prog, tc.n); got != plain {
				t.Errorf("with the coverage %v, without %v", got, plain)
			}
			if got := countsByLine(prog.Coverage); !slices.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestCoverageShared(t *testing.T) {
	c := &gostrict.Coverage{Covers: func(path string) bool { return path != "example.com/app/lib" }}
	for range 3 {
		prog := coverageProgram(t)
		prog.Coverage = c
		runCoverage(t, prog, 0)
	}
	all := c.Statements()
	if len(all) != 14 {
		t.Fatalf("got %d statements, the same file in several programs counts once and lib not at all: %v", len(all), countsByLine(c))
	}
	if s := all[0]; s.File != "example.com/app/main.go" || s.Line != 11 || s.Col != 2 || s.EndLine != 11 || s.EndCol != 15 || s.Count != 3 {
		t.Errorf("got %+v", s)
	}
	// a statement with a body ends with its begin
	if s := all[1]; s.Line != 12 || s.EndLine != 12 || s.EndCol != 32 {
		t.Errorf("got %+v", s)
	}
}

func TestCoverageAddWithoutRun(t *testing.T) {
	c := &gostrict.Coverage{}
	if len(c.Statements()) != 0 {
		t.Fatal("a new coverage has no statements")
	}
	c.Add(coverageProgram(t))
	all := c.Statements()
	if len(all) != 16 || slices.ContainsFunc(all, func(s gostrict.Statement) bool { return s.Count != 0 }) {
		t.Errorf("got %v", countsByLine(c))
	}
}
