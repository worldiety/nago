// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uischeduler_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go.wdy.de/nago/application/scheduler"
	uischeduler "go.wdy.de/nago/application/scheduler/ui"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/ui"
)

// TestDashboardTriggerAndKeptRuns checks, that the dashboard names the trigger of a run and how many runs are kept:
// with an upper bound, the amount of runs is not the one of the last 30 days.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-RETENTION, R-SCHEDULE-PAGE, R-DEC-SCHEDULE-NAGO
func TestDashboardTriggerAndKeptRuns(t *testing.T) {
	const month = "1 Läufe in den letzten 30 Tagen, Protokolle der letzten 5 Läufe werden aufbewahrt."

	tests := []struct {
		trigger   scheduler.Trigger
		by        string
		keepRuns  int
		wantName  string
		wantBound string
	}{
		{scheduler.TriggerMessage, "", 0, "Nachricht", month},
		{scheduler.TriggerMessage, "", 100, "Nachricht", "1 Läufe, höchstens die letzten 100 werden 30 Tage aufbewahrt, Protokolle der letzten 5 Läufe."},
		{scheduler.TriggerMessage, "", 3, "Nachricht", "1 Läufe, höchstens die letzten 3 werden 30 Tage aufbewahrt, Protokolle der letzten 3 Läufe."},
		{scheduler.TriggerPlan, "", 0, "Plan", month},
		{scheduler.TriggerCatchUp, "", 0, "nachgeholt", month},
		{scheduler.TriggerManual, "Anna", 0, "von Hand: Anna", month},
	}

	p := servePages(t)
	for _, tt := range tests {
		name := fmt.Sprintf("%s, höchstens %d", tt.wantName, tt.keepRuns)
		t.Run(name, func(t *testing.T) {
			at := time.Date(2027, 6, 1, 20, 0, 0, 0, time.UTC)
			run := scheduler.Run{ID: "n29.job#2027-06-01-00001", Scheduler: "n29.job", Nr: 1, StartedAt: at, CompletedAt: at.Add(time.Second),
				Outcome: scheduler.OutcomeSucceeded, Trigger: tt.trigger, By: tt.by, Due: at}
			w := p.open(t, name, uischeduler.DashboardModel{
				Status: func() (scheduler.StatusResult, error) {
					return scheduler.StatusResult{State: scheduler.Disabled, LastRun: std.Some(run), Settings: scheduler.Settings{KeepRuns: tt.keepRuns}}, nil
				},
				Runs:     func(offset, limit int) ([]scheduler.Run, int, error) { return []scheduler.Run{run}, 1, nil },
				RunLog:   func(scheduler.RunID, scheduler.LogQuery) (scheduler.LogPage, error) { return scheduler.LogPage{}, nil },
				Location: time.UTC,
				Config:   ui.Text("n29-config"),
			})
			w.WaitFor(nagotest.Text(tt.wantBound), waitLimit)

			shown := textsOfTree(w)
			if !slices.ContainsFunc(shown, func(s string) bool { return s == tt.wantName || strings.HasSuffix(s, "· "+tt.wantName) }) {
				t.Errorf("Auslöser %q fehlt: %q", tt.wantName, shown)
			}
		})
	}
}
