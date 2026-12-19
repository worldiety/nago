// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package context tells a program, whether a call, which waits for another system, may go on. Only the host creates a
// context, for a call, which may wait, e.g. a request of lib/net, and only the host ends it, e.g. when the time of the
// call is up or when nobody waits for its result any longer. A program takes it as the first parameter ctx of a
// function, passes it to each function, which waits, and asks it with Err, whether to stop:
//
//	func invoke(ctx context.Context, in Input) (Output, error) {
//		r, err := net.Send(ctx, "crm", net.NewRequest("GET", "/customers/"+in.ID, bin.Empty()))
//		if err != nil {
//			if ctx.Err() != nil {
//				return Output{}, ctx.Err()
//			}
//			return Output{}, err
//		}
//		...
//	}
//
// A function of a header package, whose first parameter is a Context, waits for another system: it returns an error as
// its last result, takes no function and is no method. A Context is a handle and has no zero value in a program. It
// crosses the boundary to the host only as a parameter itself, never inside a record, list or map: the check of a whole
// program refuses an entry point, which takes or returns such a value (GS042), and a single package exports no such
// function. Inside the program a record may keep it.
//
//gostrict:header
package context

import "go.wdy.de/nago/pkg/gostrict/std/js"

// Context is the context of a call, which the host has created. Its only method is Err.
type Context struct{ ref js.Ref }

// Err returns nil, as long as the call may go on, and otherwise why the host has ended it, e.g. that it was cancelled
// or that its time is up. A host in JavaScript never ends a context, so Err always returns nil there.
//
//gostrict:js (c) => null
func (c Context) Err() error {
	return errOf(c.ref)
}
