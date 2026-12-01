// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package rebac_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"go.wdy.de/nago/application/rebac"
)

func membership(group, user string) rebac.Triple {
	return rebac.Triple{
		Source:   rebac.Entity{Namespace: tGroup, Instance: rebac.Instance(group)},
		Relation: rebac.Member,
		Target:   rebac.Entity{Namespace: tUser, Instance: rebac.Instance(user)},
	}
}

// TestQueryIsReentrant covers, that a caller may query and write the database, while it iterates the result of a
// query, also with a concurrent writer. A query, which locked the index while scanning it, would deadlock with a
// nested query or a write within the scan.
func TestQueryIsReentrant(t *testing.T) {
	db := newRuleTestDB(t)
	for i := range 20 {
		if err := db.Put(membership("team", fmt.Sprintf("u%d", i))); err != nil {
			t.Fatal(err)
		}
	}

	stop := make(chan struct{})
	var writer sync.WaitGroup
	writer.Add(1)
	go func() {
		defer writer.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}

			_ = db.Put(membership("other", "nobody"))
			_ = db.Delete(membership("other", "nobody"))
		}
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			for triple, err := range db.Query(rebac.Select().Where().Source().Is(tGroup, "team")) {
				if err != nil {
					t.Error(err)
					return
				}

				// a nested query and a write within the loop
				for _, err := range db.Query(rebac.Select().Where().Target().Set(triple.Target)) {
					if err != nil {
						t.Error(err)
						return
					}
				}

				if err := db.Put(membership("copy", string(triple.Target.Instance))); err != nil {
					t.Error(err)
					return
				}
			}

			for triple, err := range db.All() {
				if err != nil {
					t.Error(err)
					return
				}

				if triple.Source.Instance == "copy" {
					if err := db.Delete(triple); err != nil {
						t.Error(err)
						return
					}
				}
			}
		}
	}()

	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("iterating a query deadlocks with nested queries and writes")
	}

	close(stop)
	writer.Wait()
}
