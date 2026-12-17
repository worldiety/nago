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
	"go.wdy.de/nago/pkg/blob/mem"
)

// newStaticRuleTestDB returns a database with a few static rules of different sources.
func newStaticRuleTestDB(t *testing.T) (*rebac.DB, map[rebac.StaticRule]bool) {
	t.Helper()

	db, err := rebac.NewDB(mem.NewBlobStore("rebac"))
	if err != nil {
		t.Fatal(err)
	}

	known := map[rebac.StaticRule]bool{}
	for _, src := range []rebac.Namespace{tUser, tRole, tGroup} {
		for _, rel := range []rebac.Relation{"read", "write"} {
			rule := rebac.StaticRule{Source: src, Relation: rel, Target: rebac.Global}
			db.RegisterStaticRule(rule)
			known[rule] = true
		}
	}

	return db, known
}

// TestAllStaticRulesWhileRegistering lists the rules, while others are registered, which happens whenever a
// permission is created at runtime. The race detector or the runtime itself aborts, if the rules are not protected.
func TestAllStaticRulesWhileRegistering(t *testing.T) {
	db, known := newStaticRuleTestDB(t)

	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := range 200 {
				// a new source changes the map, an existing one the slice
				db.RegisterStaticRule(rebac.StaticRule{Source: rebac.Namespace(fmt.Sprintf("src.%d.%d", w, i)), Relation: "read", Target: rebac.Global})
				db.RegisterStaticRule(rebac.StaticRule{Source: tUser, Relation: rebac.Relation(fmt.Sprintf("rel.%d.%d", w, i)), Target: rebac.Global})
			}
		})

		wg.Go(func() {
			for range 50 {
				seen := map[rebac.StaticRule]int{}
				for rule := range db.AllStaticRules() {
					seen[rule]++
				}

				for rule := range known {
					if seen[rule] != 1 {
						t.Errorf("%v: seen %d times, want once", rule, seen[rule])
						return
					}
				}
			}
		})
	}

	wg.Wait()

	count := 0
	for range db.AllStaticRules() {
		count++
	}

	if want := len(known) + 4*200*2; count != want {
		t.Errorf("got %d rules, want %d", count, want)
	}
}

// TestAllStaticRulesAllowsUsingTheDatabase ensures, that no lock is held, while the loop runs.
func TestAllStaticRulesAllowsUsingTheDatabase(t *testing.T) {
	db, known := newStaticRuleTestDB(t)

	done := make(chan int, 1)
	go func() {
		count := 0
		for rule := range db.AllStaticRules() {
			if !db.HasStaticRule(rule) {
				t.Errorf("%v: must exist", rule)
			}

			db.RegisterStaticRule(rebac.StaticRule{Source: tOther, Relation: rule.Relation, Target: tDoc})
			count++
		}
		done <- count
	}()

	select {
	case count := <-done:
		if count != len(known) {
			t.Errorf("got %d rules, want the %d, which existed when the loop started", count, len(known))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("deadlock: the rules are locked while the loop runs")
	}
}
