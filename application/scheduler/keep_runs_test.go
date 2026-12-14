// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scheduler_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"go.wdy.de/nago/application/scheduler"
)

// runByMessage runs the job once at the given time and returns the run.
func (w *world) runByMessage(p *probe, at time.Time) scheduler.Run {
	w.t.Helper()
	w.clock.set(w.t, at)
	if err := w.startByMessage(job); err != nil {
		w.t.Fatal(err)
	}

	p.next(w.t)
	w.waitNotRunning()
	run := w.runs(job)[0]
	if !run.StartedAt.Equal(at) || run.Outcome != scheduler.OutcomeSucceeded {
		w.t.Fatalf("gelungener Lauf um %v erwartet:%s", at, describeRuns([]scheduler.Run{run}))
	}

	return run
}

// waitNotRunning waits for the end of the run in progress, which includes the cleaning up.
func (w *world) waitNotRunning() {
	w.t.Helper()
	waitFor(w.t, func() string { return "Ende des Laufs:" + describeRuns(w.runs(job)) }, func() bool {
		return w.m.State(job) != scheduler.Running
	})
}

// checkKept waits, until only the runs since index first remain, and checks, that no further one goes, that the log
// files of the others are gone, and which of the runs have a log.
func (w *world) checkKept(created []scheduler.Run, first, firstWithLog int) {
	w.t.Helper()
	var want []scheduler.RunID
	for _, r := range created[first:] {
		want = append(want, r.ID)
	}
	slices.Reverse(want)

	var got []scheduler.RunID
	same := func() bool {
		got = nil
		for _, r := range w.runs(job) {
			got = append(got, r.ID)
		}

		return slices.Equal(got, want)
	}

	what := func() string { return fmt.Sprintf("Läufe %v, vorhanden %v", want, got) }
	waitFor(w.t, what, same)
	mustSettle(w.t)
	if !same() {
		w.t.Fatal("danach geändert: " + what())
	}

	if _, total, err := w.m.RunsPage(job, 0, 1); err != nil || total != len(want) {
		w.t.Fatalf("RunsPage zählt %d Läufe (%v), erwartet %d", total, err, len(want))
	}

	for i, r := range created {
		if got, want := fileExists(filepath.Join(w.logDir, r.LogFile)), i >= firstWithLog; got != want {
			w.t.Errorf("Protokoll von Lauf %d vorhanden: %v, erwartet %v", i+1, got, want)
		}

		var want error
		switch {
		case i < first:
			want = scheduler.ErrRunNotFound
		case i < firstWithLog:
			want = scheduler.ErrRunLogNotAvailable
		}

		if _, err := w.m.RunLog(job, r.ID, scheduler.LogQuery{}); !errors.Is(err, want) {
			w.t.Errorf("Protokoll von Lauf %d: %v, erwartet %v", i+1, err, want)
		}
	}
}

// TestKeepRuns checks the upper bound of the kept runs: n runs remain, of n plus one the oldest goes with its log
// file, also after a restart. The state of a durable scheduler is no run and remains.
//
// Zusagen: R-SCHEDULE-RETENTION, R-DEC-SCHEDULE-NAGO
func TestKeepRuns(t *testing.T) {
	tests := []struct {
		name         string
		keep, logs   int
		runs         int
		first        int // the oldest remaining run
		firstWithLog int
	}{
		{"höchstens 3, 3 Läufe", 3, 0, 3, 0, 0},
		{"höchstens 3, 4 Läufe", 3, 0, 4, 1, 1},
		{"höchstens 3, 7 Läufe", 3, 0, 7, 4, 4},
		{"höchstens 1, 2 Läufe", 1, 0, 2, 1, 1},
		{"höchstens 3 mit 1 Protokoll, 4 Läufe", 3, 1, 4, 1, 3},
		{"höchstens 6 mit 5 Protokollen, 7 Läufe", 6, 0, 7, 1, 2},
		{"Gegenzeile ohne Höchstzahl, 7 Läufe", 0, 0, 7, 0, 2},
	}

	for _, tt := range tests {
		for _, restart := range []string{"", "Neustart vor dem letzten Lauf", "Neustart nach dem letzten Lauf"} {
			for _, dur := range []bool{true, false} {
				name := tt.name
				if restart != "" {
					name += ", " + restart
				}
				if dur {
					name += ", dauerhaft"
				}

				t.Run(name, func(t *testing.T) {
					t0 := bln(2027, 6, 1, 10, 0)
					w := newWorld(t, t0)
					p := newProbe(w.clock)
					opts := manualOpts(job, p.run, durable(dur), keepRuns(tt.keep), keepLogs(tt.logs))
					w.configure(opts)

					var created []scheduler.Run
					for i := range tt.runs {
						at := t0.Add(time.Duration(i+1) * time.Minute)
						if i == tt.runs-1 && restart == "Neustart vor dem letzten Lauf" {
							w.restartAt(at)
							w.configure(opts)
						}

						r := w.runByMessage(p, at)
						if r.LogFile == "" || r.Entries == 0 {
							t.Fatalf("Prämisse: der neueste Lauf hat ein Protokoll mit Einträgen:%s", describeRuns([]scheduler.Run{r}))
						}

						created = append(created, r)
					}

					w.checkKept(created, tt.first, tt.firstWithLog)

					if restart == "Neustart nach dem letzten Lauf" {
						if err := w.m.Pause(job); err != nil {
							t.Fatal(err)
						}

						w.restartAt(t0.Add(time.Hour))
						w.configure(opts)
						w.checkKept(created, tt.first, tt.firstWithLog)
						if got := w.m.Suspended(job); got != dur {
							t.Errorf("pausiert nach dem Neustart: %v, erwartet %v", got, dur)
						}
					}
				})
			}
		}
	}
}

// TestKeepRunsAppliesFromTheNextRun lowers the bound of a scheduler, which has more runs already.
//
// Zusagen: R-SCHEDULE-RETENTION, R-DEC-SCHEDULE-NAGO
func TestKeepRunsAppliesFromTheNextRun(t *testing.T) {
	t0 := bln(2027, 6, 1, 10, 0)
	w := newWorld(t, t0)
	p := newProbe(w.clock)
	w.configure(manualOpts(job, p.run))
	var created []scheduler.Run
	for i := range 4 {
		created = append(created, w.runByMessage(p, t0.Add(time.Duration(i+1)*time.Minute)))
	}

	if err := w.m.Update(manualOpts(job, p.run, keepRuns(2))); err != nil {
		t.Fatal(err)
	}

	w.checkKept(created, 0, 0)
	created = append(created, w.runByMessage(p, t0.Add(5*time.Minute)))
	w.checkKept(created, 3, 3)
}

// TestKeepRunsDoesNotCountTheRunInProgress cleans up, while a run is in progress: it remains besides the newest ended
// ones. Without it, the same amount of ended runs remains.
//
// Zusagen: R-SCHEDULE-RETENTION, R-DEC-SCHEDULE-NAGO
func TestKeepRunsDoesNotCountTheRunInProgress(t *testing.T) {
	for _, running := range []bool{true, false} {
		name := "ein Lauf läuft"
		if !running {
			name = "Gegenzeile kein Lauf läuft"
		}

		t.Run(name, func(t *testing.T) {
			t0 := bln(2027, 6, 1, 10, 0)
			w := newWorld(t, t0)
			p := newProbe(w.clock)
			w.configure(manualOpts(job, p.run))
			var created []scheduler.Run
			for i := range 5 {
				created = append(created, w.runByMessage(p, t0.Add(time.Duration(i)*day)))
			}

			// applies from the next run on, thus all five are still there
			if err := w.m.Update(manualOpts(job, p.run, keepRuns(2))); err != nil {
				t.Fatal(err)
			}

			var inv *invocation
			if running {
				w.clock.set(t, t0.Add(5*day))
				p.hold.Store(true)
				if err := w.startByMessage(job); err != nil {
					t.Fatal(err)
				}

				inv = p.next(t)
				created = append(created, w.started(job, 6)[0])
			}

			// the first run expires, and the manager cleans up without a further run
			w.clock.advance(t, t0.Add(scheduler.RunRetention+time.Second))
			w.checkKept(created, 3, 3)

			if running {
				inv.finish <- nil
				w.waitNotRunning()
				w.checkKept(created, 4, 4)
			}
		})
	}
}

// TestKeepRunsKeepsTheRunOfARemovedScheduler configures a removed scheduler again, while its old runner ignores its
// cancellation: its run remains with its log file, until it has ended.
//
// Zusagen: R-SCHEDULE-RETENTION, R-DEC-SCHEDULE-NAGO
func TestKeepRunsKeepsTheRunOfARemovedScheduler(t *testing.T) {
	t0 := bln(2027, 6, 1, 10, 0)
	w := newWorld(t, t0)
	p := newProbe(w.clock)
	started, finish := make(chan struct{}), make(chan struct{})
	w.configure(manualOpts(job, func(context.Context) error {
		close(started)
		<-finish
		return nil
	}, durable(false), keepRuns(1)))
	if err := w.startByMessage(job); err != nil {
		t.Fatal(err)
	}

	<-started
	old := w.started(job, 1)[0]
	if err := w.m.Remove(job); err != nil {
		t.Fatal(err)
	}

	w.configure(manualOpts(job, p.run, durable(false), keepRuns(1)))
	var created []scheduler.Run
	for i := range 3 {
		created = append(created, w.runByMessage(p, t0.Add(time.Duration(i+1)*time.Minute)))
	}

	w.checkKept([]scheduler.Run{created[0], created[1], old, created[2]}, 2, 2)
	close(finish)
	w.checkKept([]scheduler.Run{old, created[0], created[1], created[2]}, 3, 3)
}

// TestKeepRunsReadsOnlyWhatItChanges counts the runs, which the end of a run reads: the oldest remaining one, whose
// start tells when it expires, and the one which loses its log file, but not the deleted one.
//
// Zusagen: R-NFR-SCHEDULE-RUNS, R-SCHEDULE-RETENTION, R-DEC-SCHEDULE-NAGO
func TestKeepRunsReadsOnlyWhatItChanges(t *testing.T) {
	t0 := bln(2027, 6, 1, 10, 0)
	w := newWorld(t, t0)
	p := newProbe(w.clock)
	w.configure(manualOpts(job, p.run, keepRuns(20), keepLogs(5)))
	var created []scheduler.Run
	for i := range 20 {
		created = append(created, w.runByMessage(p, t0.Add(time.Duration(i)*time.Minute)))
	}

	p.hold.Store(true)
	w.clock.set(t, t0.Add(time.Hour))
	if err := w.startByMessage(job); err != nil {
		t.Fatal(err)
	}
	inv := p.next(t)
	created = append(created, w.started(job, 21)[0])

	var mu sync.Mutex
	var read []scheduler.RunID
	hook := func(key string) {
		mu.Lock()
		defer mu.Unlock()
		read = append(read, scheduler.RunID(key))
	}
	w.onRunRead.Store(&hook)
	inv.finish <- nil
	w.waitNotRunning()
	mustSettle(t)
	w.onRunRead.Store(nil)

	mu.Lock()
	defer mu.Unlock()
	if want := []scheduler.RunID{created[1].ID, created[15].ID}; !slices.Equal(read, want) {
		t.Errorf("gelesen %v, erwartet %v", read, want)
	}

	w.checkKept(created, 1, 16)
}
