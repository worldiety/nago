// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

//go:build !gostrict

package context

import (
	stdcontext "context"

	"go.wdy.de/nago/pkg/gostrict/std/js"
)

// The functions of this file connect a context of a program with a context of a host in Go. The subset does not see
// them.

// Path is the import path of this package.
const Path = "go.wdy.de/nago/pkg/gostrict/std/context"

// New returns the context of a program, which ends with ctx: Err returns nil, until ctx is done, and then the cause of
// ctx, see [stdcontext.Cause], so that the host chooses the text of the end, e.g. with [stdcontext.WithCancelCause] or
// [stdcontext.WithDeadlineCause]. A host passes the result as an argument of an exported function, e.g. to invoke.
func New(ctx stdcontext.Context) Context {
	return Context{ref: js.NewRef(ctx)}
}

// Unwrap returns the context of the host, which c was created of, or [stdcontext.Background] for a context, which no
// host has created, e.g. of a call in JavaScript.
func Unwrap(c Context) stdcontext.Context {
	if ctx, ok := c.ref.Value().(stdcontext.Context); ok && ctx != nil {
		return ctx
	}
	return stdcontext.Background()
}

func errOf(ref js.Ref) error {
	ctx, ok := ref.Value().(stdcontext.Context)
	if !ok || ctx == nil || ctx.Err() == nil {
		return nil
	}
	return stdcontext.Cause(ctx)
}
