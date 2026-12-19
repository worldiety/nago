// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scheduler_test

import (
	"testing"
	"time"

	"go.wdy.de/nago/application/scheduler"
)

// TestLateDueOfARunIsOmitted checks, that a due which elapsed during a run is also omitted, if the loop deals with it
// only after the end of that run, next to a due after the end of the run, which must still run.
func TestLateDueOfARunIsOmitted(t *testing.T) {
	const every = time.Hour
	begin, due := bln(2027, 6, 1, 21, 0), bln(2027, 6, 1, 22, 0)
	cron := func(p *probe, on bool) scheduler.Options { return cronOpts(job, p.run, 22, 0, durable(on)) }
	schedule := func(p *probe, on bool) scheduler.Options { return intervalOpts(job, p.run, every, durable(on)) }
	repeated := func(p *probe, on bool) scheduler.Options {
		return cronOpts(job, p.run, 22, 0, durable(on), func(o *scheduler.Options) { o.Defaults.PauseTime = every })
	}

	tests := []struct {
		name    string
		opts    func(p *probe, durable bool) scheduler.Options
		durable bool
		message bool
		end     time.Time // the end of the run which is not by plan
		plan    int       // the runs by plan for the due
		next    time.Time
	}{
		{"Uhrzeit, dauerhaft, von Hand", cron, true, false, bln(2027, 6, 1, 22, 10), 0, bln(2027, 6, 2, 22, 0)},
		{"Uhrzeit, dauerhaft, Nachricht", cron, true, true, bln(2027, 6, 1, 22, 10), 0, bln(2027, 6, 2, 22, 0)},
		{"Uhrzeit, dauerhaft, Ende zur Fälligkeit", cron, true, false, due, 0, bln(2027, 6, 2, 22, 0)},
		{"Gegenzeile Uhrzeit, dauerhaft, Ende davor", cron, true, false, bln(2027, 6, 1, 21, 59), 1, bln(2027, 6, 2, 22, 0)},
		{"Abstand, dauerhaft, von Hand", schedule, true, false, bln(2027, 6, 1, 22, 10), 0, bln(2027, 6, 1, 23, 10)},
		{"Abstand, dauerhaft, Nachricht", schedule, true, true, bln(2027, 6, 1, 22, 10), 0, bln(2027, 6, 1, 23, 10)},
		{"Uhrzeit, von Hand", cron, false, false, bln(2027, 6, 1, 22, 10), 0, bln(2027, 6, 2, 22, 0)},
		{"Uhrzeit, Nachricht", cron, false, true, bln(2027, 6, 1, 22, 10), 0, bln(2027, 6, 2, 22, 0)},
		{"Gegenzeile Uhrzeit, Ende davor", cron, false, false, bln(2027, 6, 1, 21, 59), 1, bln(2027, 6, 2, 22, 0)},
		{"Uhrzeit mit Wiederholung, von Hand", repeated, false, false, bln(2027, 6, 1, 22, 10), 0, bln(2027, 6, 1, 23, 0)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t, begin)
			p := newProbe(w.clock)
			w.configure(tt.opts(p, tt.durable))
			w.waitPlanned(job, due)

			if tt.end.Before(due) {
				// the run ends before the due, so that the loop waits for the due again
				p.hold.Store(true)
				w.clock.set(t, bln(2027, 6, 1, 21, 50))
				w.mustStartNow(job, "Anna")
				inv := p.next(t)
				p.hold.Store(false)
				w.clock.set(t, tt.end)
				inv.finish <- nil
				w.ended(job, 1)
				mustSettle(t)
			}

			held, release := w.clock.holdFired()
			t.Cleanup(release)
			if !tt.end.Before(due) {
				p.hold.Store(true)
				// the reference of a Schedule must not move its due, therefore the run begins at the begin
				if tt.message {
					if err := w.startByMessage(job); err != nil {
						t.Fatal(err)
					}
				} else {
					w.mustStartNow(job, "Anna")
				}
				inv := p.next(t)
				p.hold.Store(false)
				w.fire(job, due)
				<-held
				w.clock.set(t, tt.end)
				inv.finish <- nil
				w.ended(job, 1)
				mustSettle(t)
			} else {
				// like a real timer, which fires after the due; without Durable, the plan at the due itself is the same due
				w.waitPlanned(job, due)
				w.clock.set(t, due.Add(time.Second))
				<-held
			}

			release()
			mustSettle(t)
			w.waitPlanned(job, tt.next)

			var plan int
			for _, r := range w.runs(job) {
				if r.Trigger == scheduler.TriggerPlan {
					plan++
				}
			}

			if plan != tt.plan {
				t.Fatalf("%d Läufe nach Plan erwartet:%s", tt.plan, describeRuns(w.runs(job)))
			}
		})
	}
}

// TestCatchUpOfAChangedPlanBeforeTheLastEnd checks, that a missed due of a plan which changed over a restart is caught
// up, although a run by message has ended after it.
func TestCatchUpOfAChangedPlanBeforeTheLastEnd(t *testing.T) {
	w := newWorld(t, bln(2027, 6, 1, 8, 0))
	p := newProbe(w.clock)
	w.configure(cronOpts(job, p.run, 22, 0, catchUp))
	w.fire(job, bln(2027, 6, 1, 22, 0))
	p.next(t)
	w.ended(job, 1)
	w.waitPlanned(job, bln(2027, 6, 2, 22, 0))

	w.clock.set(t, bln(2027, 6, 2, 15, 0))
	if err := w.startByMessage(job); err != nil {
		t.Fatal(err)
	}
	p.next(t)
	w.ended(job, 2)
	mustSettle(t)

	w.restartAt(bln(2027, 6, 2, 15, 20))
	w.configure(cronOpts(job, p.run, 10, 0, catchUp))
	if inv := p.next(t); inv.info.Trigger != scheduler.TriggerCatchUp || !inv.info.Due.Equal(bln(2027, 6, 2, 10, 0)) {
		t.Fatalf("Nachholen von 10:00 erwartet: %+v", inv.info)
	}

	w.ended(job, 3)
	w.waitPlanned(job, bln(2027, 6, 3, 10, 0))
	p.none(t)
}

// TestDueDuringExecuteNowStillRuns checks, that the loop of a scheduler without Durable waits for a run of ExecuteNow
// and then runs the due which elapsed meanwhile, in contrast to a run of StartNow.
func TestDueDuringExecuteNowStillRuns(t *testing.T) {
	due := bln(2027, 6, 1, 22, 0)
	w := newWorld(t, bln(2027, 6, 1, 21, 0))
	p := newProbe(w.clock)
	w.configure(cronOpts(job, p.run, 22, 0, durable(false)))
	w.waitPlanned(job, due)

	p.hold.Store(true)
	done := make(chan error, 1)
	go func() { done <- w.m.ExecuteNow(job) }()
	inv := p.next(t)
	p.hold.Store(false)
	w.fire(job, due)
	mustSettle(t)
	w.clock.set(t, bln(2027, 6, 1, 22, 10))
	inv.finish <- nil
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	runs := w.ended(job, 2)
	if r := runs[0]; r.Trigger != scheduler.TriggerPlan || !r.Due.Equal(due) {
		t.Fatalf("Lauf zur Fälligkeit nach ExecuteNow erwartet:%s", describeRuns(runs))
	}

	w.waitPlanned(job, bln(2027, 6, 2, 22, 0))
}
