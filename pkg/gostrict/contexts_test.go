// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package gostrict_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"go.wdy.de/nago/pkg/gostrict"
)

// ctxHeader is a header package with a handle; decl is added at its end and marked with // here.
const ctxHeader = `// Package hdr is a header of the test.
//
//gostrict:header
package hdr

import (
	"go.wdy.de/nago/pkg/gostrict/std/context"
	"go.wdy.de/nago/pkg/gostrict/std/js"
)

var _ context.Context

// Conn is a handle.
type Conn struct{ ref js.Ref }

// Ping answers.
//
//gostrict:host
func Ping() int32 { return 0 }
`

// ctxProgram uses hdr.Ping, so that the header is part of the program.
const ctxProgram = `// Package p is the program of the test.
package p

import "llm.local/p/hdr"

func Run() int32 { return hdr.Ping() }
`

// ctxProgramWith is ctxProgram, which also imports std/context, for the declarations of a row.
const ctxProgramWith = `// Package p is the program of the test.
package p

import (
	"go.wdy.de/nago/pkg/gostrict/std/context"

	"llm.local/p/hdr"
)

func Run() int32 { return hdr.Ping() }
`

// ctxFetch is a waiting function of the header, which a program may call.
const ctxFetch = `
// Fetch waits for another system.
//
//gostrict:host
func Fetch(ctx context.Context, id string) (string, error) { return "", nil }
`

// ctxCheck checks the program with the header and the declarations and returns the findings in the line of the mark
// // here of the file and all findings as text.
func ctxCheck(t *testing.T, header, program string) (atMark []gostrict.Diagnostic, all string) {
	t.Helper()
	prog, err := gostrict.LoadModules("llm.local/p", gostrict.Module{Path: "llm.local/p", Trusted: true, FS: fstest.MapFS{
		"p.go":     {Data: []byte(program)},
		"hdr/h.go": {Data: []byte(header)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	diags := gostrict.Check(prog)
	for _, src := range []struct{ file, text string }{{"hdr/h.go", header}, {"p.go", program}} {
		for i, line := range strings.Split(src.text, "\n") {
			if !strings.Contains(line, "// here") {
				continue
			}
			for _, d := range diags {
				if strings.HasSuffix(d.File, src.file) && d.Line == i+1 {
					atMark = append(atMark, d)
				}
			}
		}
	}
	return atMark, diags.Text()
}

// TestWaitingFunctionsOfAHeader checks the rule of a function of a header package, whose first parameter is a
// context of std/context: it returns an error as its last result, takes no function and is no method. Each refused
// declaration stands next to an accepted one, which differs only in the rule.
func TestWaitingFunctionsOfAHeader(t *testing.T) {
	for _, tt := range []struct {
		name, decl string
		refused    bool
	}{
		{name: "a function with ctx and an error", decl: "//gostrict:host\nfunc Fetch(ctx context.Context, id string) (string, error) { return \"\", nil } // here\n"},
		{name: "a function with ctx and only an error", decl: "//gostrict:host\nfunc Store(ctx context.Context, id string) error { return nil } // here\n"},
		{name: "a function with ctx without an error", decl: "//gostrict:host\nfunc Fetch(ctx context.Context, id string) string { return \"\" } // here\n", refused: true},
		{name: "a function with ctx, which takes a function", decl: "//gostrict:host\nfunc Fetch(ctx context.Context, done func(s string)) error { return nil } // here\n", refused: true},
		{name: "counterpart: the same function without ctx takes a function", decl: "//gostrict:host\n//gostrict:calls later\nfunc Later(done func(s string)) { } // here\n"},
		{name: "a method with ctx", decl: "//gostrict:host\nfunc (c Conn) Fetch(ctx context.Context, id string) (string, error) { return \"\", nil } // here\n", refused: true},
		{name: "counterpart: a method of the handle without ctx", decl: "//gostrict:host\nfunc (c Conn) Name() string { return \"\" } // here\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			header := ctxHeader + "\n// Decl is the declaration of the row.\n//\n" + tt.decl
			at, all := ctxCheck(t, header, ctxProgram)
			if tt.refused && len(at) == 0 {
				t.Errorf("want a finding at the declaration, got:\n%s", all)
			}
			if !tt.refused && all != "" {
				t.Errorf("want no finding, got:\n%s", all)
			}
		})
	}
}

// TestContextInAProgram checks, that a program passes its context on and may keep it in its own values, while a
// context has no zero value in a program.
func TestContextInAProgram(t *testing.T) {
	for _, tt := range []struct {
		name, decl string
		refused    bool
	}{
		{name: "an entry passes its context to a waiting function", decl: "func Get(ctx context.Context, id string) (string, error) { return hdr.Fetch(ctx, id) } // here\n"},
		{name: "a struct of the package keeps the context", decl: "type holder struct{ c context.Context }\n\nfunc Get(ctx context.Context, id string) (string, error) {\n\th := holder{c: ctx}\n\treturn hdr.Fetch(h.c, id) // here\n}\n"},
		{name: "the zero value of a context", decl: "func Get(id string) (string, error) {\n\tvar c context.Context // here\n\treturn hdr.Fetch(c, id)\n}\n", refused: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			at, all := ctxCheck(t, ctxHeader+ctxFetch, ctxProgramWith+"\n"+tt.decl)
			if tt.refused && len(at) == 0 {
				t.Errorf("want a finding at the marked line, got:\n%s", all)
			}
			if !tt.refused && all != "" {
				t.Errorf("want no finding, got:\n%s", all)
			}
		})
	}
}
