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

// TestDashboardUnplanned checks, that the dashboard says what the next run waits for, but only while no due is planned and
// the scheduler neither runs nor is paused.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-PAGE
func TestDashboardUnplanned(t *testing.T) {
	const message, none = "bei der nächsten Nachricht", "nicht geplant"

	due := time.Now().Add(time.Hour)
	tests := []struct {
		name, unplanned string
		status          scheduler.StatusResult
		want            string
		hidden          []string
	}{
		{"ohne Fälligkeit", message, scheduler.StatusResult{State: scheduler.Stopped}, message, []string{none}},
		{"abgeschaltet", message, scheduler.StatusResult{State: scheduler.Disabled}, message, []string{none}},
		{"ohne Text", "", scheduler.StatusResult{State: scheduler.Stopped}, none, []string{message}},
		{"mit Fälligkeit", message, scheduler.StatusResult{State: scheduler.Paused, NextPlannedAt: due}, due.UTC().Format("02.01.2006"), []string{message, none}},
		{"pausiert", message, scheduler.StatusResult{State: scheduler.Paused, Suspended: true}, "bis zum Fortsetzen", []string{message, none}},
		{"läuft", message, scheduler.StatusResult{State: scheduler.Running, LastStartedAt: time.Now()}, "läuft gerade", []string{message, none}},
	}

	p := servePages(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := p.open(t, tt.name, uischeduler.DashboardModel{
				Status:    func() (scheduler.StatusResult, error) { return tt.status, nil },
				Runs:      func(offset, limit int) ([]scheduler.Run, int, error) { return nil, 0, nil },
				RunLog:    func(scheduler.RunID, scheduler.LogQuery) (scheduler.LogPage, error) { return scheduler.LogPage{}, nil },
				Location:  time.UTC,
				Config:    ui.Text("n29-config"),
				Unplanned: tt.unplanned,
			})
			w.WaitFor(nagotest.TextContains(tt.want), waitLimit)

			for _, s := range textsOfTree(w) {
				for _, h := range tt.hidden {
					if strings.Contains(s, h) {
						t.Errorf("%q steht da, erwartet nur %q", s, tt.want)
					}
				}
			}
		})
	}
}
