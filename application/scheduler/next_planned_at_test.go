// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scheduler_test

import (
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"go.wdy.de/nago/application/scheduler"
)

// nextPlannedRepeats is the amount of fresh schedulers per row. The loop of a scheduler runs in its own goroutine,
// so a single try may read after the loop by chance; the repetitions make a read before the loop certain enough.
const nextPlannedRepeats = 200

// TestNextPlannedAtImmediately checks, that NextPlannedAt of a durable scheduler returns the due, which the
// scheduler plans, right after the call which changes the plan, without any wait: after Configure (which starts
// the loop) and Start, Update, Pause, Resume and SetReference, for the plans "Abstand" (Schedule) and "Uhrzeit"
// (Cron). A paused, disabled or manual scheduler has no due and returns the zero time. The value read immediately
// must be the one, which the same scheduler reports after its loop has reacted, see settledPlan.
func TestNextPlannedAtImmediately(t *testing.T) {
	// Start of a scheduler, which already loops, logs each time
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	t0 := bln(2027, 6, 1, 10, 0)
	t1 := bln(2027, 6, 1, 10, 10)
	t2 := bln(2027, 6, 1, 10, 20)
	var none time.Time

	with := func(f func(p *probe) scheduler.Options, mods ...func(*scheduler.Options)) func(p *probe) scheduler.Options {
		return func(p *probe) scheduler.Options {
			o := f(p)
			for _, mod := range mods {
				mod(&o)
			}

			return o
		}
	}

	every60 := func(p *probe) scheduler.Options { return intervalOpts(job, p.run, time.Hour) }
	every30 := func(p *probe) scheduler.Options { return intervalOpts(job, p.run, 30*time.Minute) }
	at22 := func(p *probe) scheduler.Options { return cronOpts(job, p.run, 22, 0) }
	at20 := func(p *probe) scheduler.Options { return cronOpts(job, p.run, 20, 0) }
	disabled := func(o *scheduler.Options) { o.Defaults.Disabled = true }
	manual := func(o *scheduler.Options) { o.Kind = scheduler.Manual }

	clockAt := func(at time.Time) func(t *testing.T, w *world) {
		return func(t *testing.T, w *world) { w.clock.set(t, at) }
	}

	pausedFrom := func(pause, resume time.Time) func(t *testing.T, w *world) {
		return func(t *testing.T, w *world) {
			w.clock.set(t, pause)
			if err := w.m.Pause(job); err != nil {
				t.Fatal(err)
			}

			settledPlan(t, w, none, "nach Pause")
			w.clock.set(t, resume)
		}
	}

	update := func(f func(p *probe) scheduler.Options) func(w *world, p *probe) error {
		return func(w *world, p *probe) error { return w.m.Update(f(p)) }
	}

	pause := func(w *world, p *probe) error { return w.m.Pause(job) }
	resume := func(w *world, p *probe) error { return w.m.Resume(job) }
	reference := func(at time.Time) func(w *world, p *probe) error {
		return func(w *world, p *probe) error { return w.m.SetReference(job, at) }
	}

	tests := []struct {
		name    string
		initial func(p *probe) scheduler.Options
		before  time.Time                      // planned after Configure, before prepare and act
		prepare func(t *testing.T, w *world)   // after the scheduler has settled, before act
		act     func(w *world, p *probe) error // nil: Configure and Start are the calls, which are read
		want    time.Time
	}{
		{name: "Configure+Start, Abstand 60 Minuten", initial: every60,
			want: bln(2027, 6, 1, 11, 0)},
		{name: "Configure+Start, Uhrzeit 22:00", initial: at22,
			want: bln(2027, 6, 1, 22, 0)},
		{name: "Gegenzeile Configure+Start, Abstand deaktiviert: Nullwert", initial: with(every60, disabled),
			want: none},
		{name: "Gegenzeile Configure+Start, Uhrzeit deaktiviert: Nullwert", initial: with(at22, disabled),
			want: none},
		{name: "Gegenzeile Configure+Start, manuell: Nullwert", initial: with(every60, manual),
			want: none},

		{name: "Update Abstand 60 auf 30 Minuten: 30 Minuten ab dem Update", initial: every60, before: bln(2027, 6, 1, 11, 0),
			prepare: clockAt(t1), act: update(every30), want: bln(2027, 6, 1, 10, 40)},
		{name: "Update Uhrzeit 22:00 auf 20:00", initial: at22, before: bln(2027, 6, 1, 22, 0),
			prepare: clockAt(t1), act: update(at20), want: bln(2027, 6, 1, 20, 0)},
		{name: "Update Abstand auf deaktiviert: Nullwert", initial: every60, before: bln(2027, 6, 1, 11, 0),
			prepare: clockAt(t1), act: update(with(every60, disabled)), want: none},
		{name: "Update Uhrzeit auf deaktiviert: Nullwert", initial: at22, before: bln(2027, 6, 1, 22, 0),
			prepare: clockAt(t1), act: update(with(at22, disabled)), want: none},
		{name: "Update Abstand auf manuell: Nullwert", initial: every60, before: bln(2027, 6, 1, 11, 0),
			prepare: clockAt(t1), act: update(with(every60, manual)), want: none},
		{name: "Gegenzeile Update deaktiviert auf Abstand 60 Minuten", initial: with(every60, disabled), before: none,
			act: update(every60), want: bln(2027, 6, 1, 11, 0)},
		{name: "Gegenzeile Update deaktiviert auf Uhrzeit 22:00", initial: with(at22, disabled), before: none,
			act: update(at22), want: bln(2027, 6, 1, 22, 0)},

		{name: "Pause Abstand: Nullwert", initial: every60, before: bln(2027, 6, 1, 11, 0),
			prepare: clockAt(t1), act: pause, want: none},
		{name: "Pause Uhrzeit: Nullwert", initial: at22, before: bln(2027, 6, 1, 22, 0),
			prepare: clockAt(t1), act: pause, want: none},
		{name: "Gegenzeile Resume Abstand: 60 Minuten ab dem Fortsetzen", initial: every60, before: bln(2027, 6, 1, 11, 0),
			prepare: pausedFrom(t1, t2), act: resume, want: bln(2027, 6, 1, 11, 20)},
		{name: "Gegenzeile Resume Uhrzeit: wieder 22:00", initial: at22, before: bln(2027, 6, 1, 22, 0),
			prepare: pausedFrom(t1, t2), act: resume, want: bln(2027, 6, 1, 22, 0)},

		{name: "SetReference Abstand: 60 Minuten ab dem Bezug", initial: every60, before: bln(2027, 6, 1, 11, 0),
			prepare: clockAt(t1), act: reference(t1), want: bln(2027, 6, 1, 11, 10)},
		{name: "SetReference Uhrzeit: bleibt 22:00", initial: at22, before: bln(2027, 6, 1, 22, 0),
			prepare: clockAt(t1), act: reference(t1), want: bln(2027, 6, 1, 22, 0)},
	}

	type read struct {
		after string
		at    time.Time
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			red, zeros := 0, 0
			var first string
			for i := range nextPlannedRepeats {
				w := newWorldIn(t, t0, "")
				p := newProbe(w.clock)
				var reads []read

				if tt.act == nil {
					err := w.m.Configure(tt.initial(p))
					reads = append(reads, read{"Configure", w.m.NextPlannedAt(job)})
					if err != nil {
						t.Fatal(err)
					}

					w.ids = append(w.ids, job)
					err = w.m.Start(job)
					reads = append(reads, read{"Start", w.m.NextPlannedAt(job)})
					if err != nil {
						t.Fatal(err)
					}
				} else {
					if err := w.m.Configure(tt.initial(p)); err != nil {
						t.Fatal(err)
					}

					w.ids = append(w.ids, job)
					settledPlan(t, w, tt.before, "nach Configure")
					if tt.prepare != nil {
						tt.prepare(t, w)
					}

					err := tt.act(w, p)
					reads = append(reads, read{"dem Aufruf", w.m.NextPlannedAt(job)})
					if err != nil {
						t.Fatal(err)
					}
				}

				// the same scheduler reports want, after its loop has reacted, so want is the due which it plans
				settledPlan(t, w, tt.want, "danach")

				wrong := false
				for _, r := range reads {
					if r.at.Equal(tt.want) {
						continue
					}

					if !wrong {
						red++
						wrong = true
					}

					if r.at.IsZero() {
						zeros++
					}

					if first == "" {
						first = fmt.Sprintf("Wiederholung %d, unmittelbar nach %s: %v", i+1, r.after, r.at)
					}
				}

				p.none(t)
				w.shutdown()
			}

			t.Logf("unmittelbar gelesen falsch in %d von %d Wiederholungen", red, nextPlannedRepeats)
			if red > 0 {
				t.Errorf("NextPlannedAt unmittelbar danach in %d von %d Wiederholungen nicht %v, das derselbe Scheduler danach meldet; falsch gelesen als Nullwert %d-mal; zuerst %s",
					red, nextPlannedRepeats, tt.want, zeros, first)
			}
		})
	}
}

// settledPlan waits until the loop of job shows, that it has reacted: a due is planned with a timer armed for it,
// or the zero time is planned in the state Disabled. It then waits until each goroutine blocks and fails, if
// NextPlannedAt has changed meanwhile. Another result fails after waitLimit.
func settledPlan(t *testing.T, w *world, want time.Time, what string) {
	t.Helper()
	describe := func() string {
		return fmt.Sprintf("%s: geplant %v, erwartet %v; Zeitgeber %v, Zustand %v, ausgesetzt %v, Läufe:%s",
			what, w.m.NextPlannedAt(job), want, w.clock.deadlines(), w.m.State(job), w.m.Suspended(job), describeRuns(w.runs(job)))
	}

	waitFor(t, describe, func() bool {
		if !w.m.NextPlannedAt(job).Equal(want) {
			return false
		}

		if want.IsZero() {
			return w.m.State(job) == scheduler.Disabled
		}

		return w.clock.hasTimer(want)
	})

	if !idle() {
		t.Fatalf("%s: die Goroutinen kommen nicht innerhalb von %v zur Ruhe", what, waitLimit)
	}

	if got := w.m.NextPlannedAt(job); !got.Equal(want) {
		t.Fatalf("nach dem Zur-Ruhe-Kommen geändert: %s", describe())
	}
}

// idle is settle, which also counts a goroutine as busy, which the runtime holds for the garbage collector or has
// preempted: such a goroutine continues without any event. It reports true after two snapshots in a row, in which
// each goroutine except the calling one blocks, and false, if that does not happen within waitLimit.
func idle() bool {
	busy := []string{"running", "runnable", "syscall", "preempted", "copystack", "GC", "garbage collection",
		"stopping the world", "wait for GC cycle", "flushing proc caches", "debug call", "trace"}
	deadline := time.Now().Add(waitLimit)
	buf := make([]byte, 1<<20)
	calm := 0
	for calm < 2 {
		if time.Now().After(deadline) {
			return false
		}

		n := runtime.Stack(buf, true)
		if n == len(buf) {
			buf = make([]byte, 2*len(buf))
			continue
		}

		calm++
		for _, block := range strings.Split(string(buf[:n]), "\n\n")[1:] {
			head, _, _ := strings.Cut(block, "\n")
			_, status, ok := strings.Cut(head, "[")
			if ok && slices.ContainsFunc(busy, func(b string) bool { return strings.HasPrefix(status, b) }) {
				calm = 0
				break
			}
		}

		runtime.Gosched()
	}

	return true
}
