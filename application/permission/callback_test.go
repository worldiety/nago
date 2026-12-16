// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package permission

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type callbackTestUseCase func()

// callbackTestSeq makes the ids unique, because a permission is never removed, e.g. for -count.
var callbackTestSeq atomic.Int64

// TestCloseCallbackWhileRegistering closes callbacks, while permissions are registered, like an application, which is
// destroyed next to another one. A closed callback must never be called again, not even by a registration, which has
// already begun. The plain variable closed lets the race detector find a callback, which still runs.
func TestCloseCallbackWhileRegistering(t *testing.T) {
	before := globalRegisterCallbacks.Len()
	done := make(chan struct{})

	go func() {
		defer close(done)

		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 200 {
					register[callbackTestUseCase](Permission{ID: ID(fmt.Sprintf("nago.test.callback.p%d", callbackTestSeq.Add(1)))}, 1)
				}
			})

			wg.Go(func() {
				for range 200 {
					closed := false
					unregister := OnPermissionRegistered(func(Permission) {
						if closed {
							t.Error("called after close")
						}
					})
					unregister()
					closed = true
					unregister() // closing twice has no effect
				}
			})
		}
		wg.Wait()
	}()

	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("registering and closing block each other")
	}

	if n := globalRegisterCallbacks.Len(); n != before {
		t.Errorf("expected %d remaining callbacks, got %d", before, n)
	}
}
