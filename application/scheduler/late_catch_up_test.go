// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scheduler

import (
	"context"
	"testing"
	"time"
)

// TestFireOmitsAHandledDue checks fire alone, because a catch up waits for no timer which a test could hold: a due which
// the end of a run has handled since the decision does not run, next to a later one.
func TestFireOmitsAHandledDue(t *testing.T) {
	lastDue := time.Date(2027, 6, 1, 22, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		due  time.Time
		runs int
	}{
		{"handled", lastDue, 0},
		{"later", lastDue.Add(time.Minute), 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runs := 0
			m := NewManagerWith(t.Context(), ManagerOptions{LogDir: t.TempDir()})
			s, err := m.newScheduler(Options{ID: "job", Kind: Cron, Durable: true, Runner: func(context.Context) error {
				runs++
				return nil
			}})
			if err != nil {
				t.Fatal(err)
			}

			s.plan.LastDue = lastDue
			s.fire(t.Context(), tt.due, TriggerCatchUp)
			if runs != tt.runs {
				t.Fatalf("got %d runs, want %d", runs, tt.runs)
			}

			// the lock has been released
			if !s.lockUnlessRunning() {
				t.Fatal("a run is in progress")
			}
		})
	}
}
