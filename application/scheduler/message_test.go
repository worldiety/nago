// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scheduler_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"go.wdy.de/nago/application/scheduler"
)

// messageKinds are the schedulers, for which a run by message is checked. None of them has a due within a test.
var messageKinds = []struct {
	name string
	opts func(p *probe) scheduler.Options
}{
	{"von Hand, dauerhaft", func(p *probe) scheduler.Options { return manualOpts(job, p.run) }},
	{"Uhrzeit, dauerhaft", func(p *probe) scheduler.Options { return cronOpts(job, p.run, 22, 0) }},
	{"Abstand, dauerhaft", func(p *probe) scheduler.Options { return intervalOpts(job, p.run, 30*day) }},
	{"von Hand", func(p *probe) scheduler.Options { return manualOpts(job, p.run, durable(false)) }},
	{"Abstand, Verzögerung nach dem Start", func(p *probe) scheduler.Options {
		return intervalOpts(job, p.run, 30*day, durable(false), func(o *scheduler.Options) { o.Defaults.StartDelay = 30 * day })
	}},
}

// TestStartByMessage checks, that a message begins a run without waiting for it, unless a run is in progress or the
// scheduler is paused, stopped or disabled. Each refusal stands next to StartNow of a person in the same state, which
// begins a run also then: the scheduler could have run.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-PAUSE, R-SCHEDULE-OVERLAP, R-DEC-SCHEDULE-NAGO
func TestStartByMessage(t *testing.T) {
	type start = func(w *world, p *probe, opts scheduler.Options) []*invocation // returns the held runs
	must := func(w *world, err error) {
		w.t.Helper()
		if err != nil {
			w.t.Fatal(err)
		}
	}
	disable := func(w *world, disabled bool) {
		w.t.Helper()
		opts, _ := w.m.Options(job)
		opts.Defaults.Disabled = disabled
		must(w, w.m.Update(opts))
	}

	tests := []struct {
		name        string
		setup       start
		wantMessage error
		wantManual  error
		durable     bool // only for a durable scheduler
	}{
		{"nichts läuft", func(w *world, p *probe, _ scheduler.Options) []*invocation { return nil }, nil, nil, false},

		{"während eines Laufs durch eine Nachricht", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			must(w, w.startByMessage(job))
			return []*invocation{p.next(w.t)}
		}, scheduler.ErrRunning, scheduler.ErrRunning, false},
		{"während eines Laufs von Hand", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			w.mustStartNow(job, "Bea")
			return []*invocation{p.next(w.t)}
		}, scheduler.ErrRunning, scheduler.ErrRunning, false},
		{"Gegenzeile nach dem Ende eines Laufs", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			must(w, w.startByMessage(job))
			p.next(w.t).finish <- nil
			w.ended(job, 1)
			return nil
		}, nil, nil, false},

		{"pausiert", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			must(w, w.m.Pause(job))
			return nil
		}, scheduler.ErrPaused, nil, false},
		{"pausiert während eines Laufs", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			must(w, w.startByMessage(job))
			inv := p.next(w.t)
			must(w, w.m.Pause(job))
			return []*invocation{inv}
		}, scheduler.ErrPaused, scheduler.ErrRunning, false},
		{"Gegenzeile pausiert und fortgesetzt", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			must(w, w.m.Pause(job))
			must(w, w.m.Resume(job))
			return nil
		}, nil, nil, false},
		{"vor dem Neustart pausiert", func(w *world, p *probe, opts scheduler.Options) []*invocation {
			must(w, w.m.Pause(job))
			w.restartAt(bln(2027, 6, 1, 20, 30))
			w.configure(opts)
			return nil
		}, scheduler.ErrPaused, nil, true},
		{"Gegenzeile Neustart ohne Pause", func(w *world, p *probe, opts scheduler.Options) []*invocation {
			w.restartAt(bln(2027, 6, 1, 20, 30))
			w.configure(opts)
			return nil
		}, nil, nil, true},
		{"Gegenzeile nach dem Neustart fortgesetzt", func(w *world, p *probe, opts scheduler.Options) []*invocation {
			must(w, w.m.Pause(job))
			w.restartAt(bln(2027, 6, 1, 20, 30))
			w.configure(opts)
			must(w, w.m.Resume(job))
			return nil
		}, nil, nil, true},

		{"angehalten", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			must(w, w.m.Stop(job))
			return nil
		}, scheduler.ErrPaused, nil, false},
		{"Gegenzeile angehalten und wieder gestartet", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			must(w, w.m.Stop(job))
			must(w, w.m.Start(job))
			return nil
		}, nil, nil, false},

		{"deaktiviert", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			disable(w, true)
			return nil
		}, scheduler.ErrPaused, nil, false},
		{"Gegenzeile deaktiviert und wieder aktiviert", func(w *world, p *probe, _ scheduler.Options) []*invocation {
			disable(w, true)
			disable(w, false)
			return nil
		}, nil, nil, false},
	}

	starts := []struct {
		name    string
		call    func(w *world) error
		want    func(i int) error
		trigger scheduler.Trigger
		by      string
	}{
		{"Nachricht", func(w *world) error { return w.startByMessage(job) }, func(i int) error { return tests[i].wantMessage }, scheduler.TriggerMessage, ""},
		{"von Hand", func(w *world) error { return w.startNow(job, "Anna") }, func(i int) error { return tests[i].wantManual }, scheduler.TriggerManual, "Anna"},
	}

	for _, kind := range messageKinds {
		for i, tt := range tests {
			for _, st := range starts {
				t.Run(kind.name+"/"+tt.name+"/"+st.name, func(t *testing.T) {
					w := newWorld(t, bln(2027, 6, 1, 20, 0))
					p := newProbe(w.clock)
					p.hold.Store(true)
					opts := kind.opts(p)
					if tt.durable && !opts.Durable {
						t.Skip("der Zustand überlebt nur bei einem dauerhaften Scheduler")
					}

					w.configure(opts)
					held := tt.setup(w, p, opts)
					// so that the run to check is the newest one
					w.clock.set(t, bln(2027, 6, 1, 21, 0))
					before := len(w.runs(job))

					err := st.call(w)
					if want := st.want(i); !errors.Is(err, want) {
						t.Fatalf("%v, erwartet %v", err, want)
					}

					n := before
					if err == nil {
						n++
						now := w.clock.Now()
						inv := p.next(t)
						if want := (scheduler.RunInfo{Due: now, Trigger: st.trigger, By: st.by}); !inv.hasInfo || inv.info != want {
							t.Fatalf("RunInfo %+v (vorhanden %v), erwartet %+v", inv.info, inv.hasInfo, want)
						}

						runs := w.started(job, n)
						if r := runs[0]; r.Trigger != st.trigger || r.By != st.by || !r.Due.Equal(now) || r.Outcome != scheduler.OutcomeRunning {
							t.Fatalf("laufender Lauf erwartet:%s", describeRuns(runs))
						}

						held = append(held, inv)
					}

					for _, inv := range held {
						inv.finish <- nil
					}

					w.ended(job, n)
					mustSettle(t)
					p.none(t)
				})
			}
		}
	}

	t.Run("unbekannter Scheduler", func(t *testing.T) {
		w := newWorld(t, bln(2027, 6, 1, 20, 0))
		if err := w.startByMessage("unbekannt"); err == nil || errors.Is(err, scheduler.ErrPaused) || errors.Is(err, scheduler.ErrRunning) {
			t.Fatalf("anderer Fehler erwartet: %v", err)
		}
	})
}

// TestRunByMessageIsNoReference checks, that a run by message does not move the reference of the plan, while its end
// is the end of the previous run like that of every run.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-PLAN-INTERVAL, R-DEC-SCHEDULE-NAGO
func TestRunByMessageIsNoReference(t *testing.T) {
	tests := []struct {
		name   string
		start  func(w *world) error
		during time.Time
	}{
		{"Nachricht: der Bezug bleibt", func(w *world) error { return w.startByMessage(job) }, bln(2027, 6, 1, 11, 0)},
		{"Gegenzeile von Hand: der Beginn wird Bezug", func(w *world) error { return w.startNow(job, "Anna") }, bln(2027, 6, 1, 11, 20)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t, bln(2027, 6, 1, 10, 0))
			p := newProbe(w.clock)
			p.hold.Store(true)
			w.configure(intervalOpts(job, p.run, time.Hour))
			w.waitPlanned(job, bln(2027, 6, 1, 11, 0))

			w.clock.set(t, bln(2027, 6, 1, 10, 20))
			if err := tt.start(w); err != nil {
				t.Fatal(err)
			}

			inv := p.next(t)
			w.m.Wake(job) // plans again with the reference during the run
			if next := w.m.NextPlannedAt(job); !next.Equal(tt.during) {
				t.Errorf("während des Laufs geplant auf %v, erwartet %v", next, tt.during)
			}

			w.clock.set(t, bln(2027, 6, 1, 10, 30))
			inv.finish <- nil
			w.ended(job, 1)
			w.waitPlanned(job, bln(2027, 6, 1, 11, 30))
		})
	}
}

// TestDueDuringARunByMessage checks, that a due of the plan during a run by message is omitted, with and without
// Durable, next to the same due without such a run.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-OVERLAP, R-DEC-SCHEDULE-NAGO
func TestDueDuringARunByMessage(t *testing.T) {
	tests := []struct {
		name    string
		message bool
		durable bool
		trigger scheduler.Trigger
	}{
		{"dauerhaft, Nachricht", true, true, scheduler.TriggerMessage},
		{"Gegenzeile dauerhaft, ohne Nachricht", false, true, scheduler.TriggerPlan},
		{"Nachricht", true, false, scheduler.TriggerMessage},
		{"Gegenzeile ohne Nachricht", false, false, scheduler.TriggerPlan},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			due := bln(2027, 6, 1, 22, 0)
			w := newWorld(t, bln(2027, 6, 1, 21, 0))
			p := newProbe(w.clock)
			p.hold.Store(true)
			w.configure(cronOpts(job, p.run, 22, 0, durable(tt.durable)))
			w.waitPlanned(job, due)
			if tt.message {
				if err := w.startByMessage(job); err != nil {
					t.Fatal(err)
				}
			}

			// like a real timer, which fires after the due; without Durable, the plan at the due itself is the same due
			w.clock.set(t, due.Add(time.Second))
			if tt.message {
				// the due has been omitted, while the run is in progress
				w.waitPlanned(job, bln(2027, 6, 2, 22, 0))
			}

			inv := p.next(t)
			w.clock.set(t, bln(2027, 6, 1, 22, 10))
			inv.finish <- nil
			runs := w.ended(job, 1)
			if runs[0].Trigger != tt.trigger {
				t.Fatalf("Auslöser %d erwartet:%s", tt.trigger, describeRuns(runs))
			}

			w.waitPlanned(job, bln(2027, 6, 2, 22, 0))
			p.none(t)
		})
	}
}

// halts are the calls, which prevent a run by message, with their counterparts.
var halts = []struct {
	name       string
	halt, undo func(m *scheduler.Manager) error
}{
	{"Pause", func(m *scheduler.Manager) error { return m.Pause(job) }, func(m *scheduler.Manager) error { return m.Resume(job) }},
	{"Stop", func(m *scheduler.Manager) error { return m.Stop(job) }, func(m *scheduler.Manager) error { return m.Start(job) }},
}

// TestPauseWaitsForTheBeginOfARunByMessage forces a pause into the begin of a run by message: the pause returns only
// after the run has begun.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-PAUSE, R-DEC-SCHEDULE-NAGO
func TestPauseWaitsForTheBeginOfARunByMessage(t *testing.T) {
	for _, h := range halts {
		t.Run(h.name, func(t *testing.T) {
			w := newWorld(t, bln(2027, 6, 1, 20, 0))
			p := newProbe(w.clock)
			w.configure(manualOpts(job, p.run))

			halted := make(chan error, 1)
			begun := w.onceStored(func(r scheduler.Run) bool { return r.Trigger == scheduler.TriggerMessage }, func() {
				go func() { halted <- h.halt(w.m) }()
				if !settle() {
					t.Error("die Goroutinen kommen im Fenster nicht zur Ruhe")
				}

				select {
				case err := <-halted:
					t.Errorf("%s kehrt zurück (%v), während ein Lauf beginnt", h.name, err)
				default:
				}
			})

			if err := w.startByMessage(job); err != nil {
				t.Fatal(err)
			}

			<-begun
			if err := returns(t, h.name, func() error { return <-halted }); err != nil {
				t.Fatal(err)
			}

			p.next(t)
			w.ended(job, 1)
			if err := w.startByMessage(job); !errors.Is(err, scheduler.ErrPaused) {
				t.Fatalf("%v, erwartet %v", err, scheduler.ErrPaused)
			}
		})
	}
}

// TestPauseBeforeTheBeginOfARunByMessage forces a pause between the call of StartByMessage and the begin of its run:
// the call waits for a run, which stores its end, when the pause returns. Then no run follows, and a person, who waits
// for the same end, begins the only one. Without the pause, the message does.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-PAUSE, R-SCHEDULE-RUN-NOW, R-DEC-SCHEDULE-NAGO
func TestPauseBeforeTheBeginOfARunByMessage(t *testing.T) {
	for _, h := range halts {
		for _, halt := range []bool{true, false} {
			name := h.name
			if !halt {
				name = "Gegenzeile ohne " + h.name
			}

			t.Run(name, func(t *testing.T) {
				w := newWorld(t, bln(2027, 6, 1, 20, 0))
				p := newProbe(w.clock)
				p.hold.Store(true)
				w.configure(manualOpts(job, p.run))
				w.mustStartNow(job, "Anna")
				inv := p.next(t)
				p.hold.Store(false)

				message := make(chan error, 1)
				stored := w.onceStored(manualEnd, func() {
					go func() { message <- w.m.StartByMessage(job) }()
					if !settle() {
						t.Error("die Goroutinen kommen im Fenster nicht zur Ruhe")
					}

					if halt {
						if err := h.halt(w.m); err != nil {
							t.Error(err)
						}
					}
				})

				inv.finish <- nil
				<-stored
				err := returns(t, "StartByMessage", func() error { return <-message })
				if !halt {
					if err != nil {
						t.Fatal(err)
					}

					p.next(t)
					w.ended(job, 2)
					return
				}

				if !errors.Is(err, scheduler.ErrPaused) {
					t.Fatalf("%v, erwartet %v", err, scheduler.ErrPaused)
				}

				mustSettle(t)
				p.none(t)
				w.ended(job, 1)
				w.mustStartNow(job, "Bea")
				p.next(t)
				w.ended(job, 2)
			})
		}
	}
}

// TestRefusedMessageWakesAWaitingStart forces a refusal of a message, while StartNow waits for the same end of a run:
// the refusal must not leave it waiting for the end of a run, which never begins. Which of both comes first after the
// end is up to the scheduler, so a message which comes second finds the run of StartNow.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-RUN-NOW, R-DEC-SCHEDULE-NAGO
func TestRefusedMessageWakesAWaitingStart(t *testing.T) {
	w := newWorld(t, bln(2027, 6, 1, 20, 0))
	p := newProbe(w.clock)
	p.hold.Store(true)
	w.configure(manualOpts(job, p.run))
	w.mustStartNow(job, "Anna")
	inv := p.next(t)

	message, manual := make(chan error, 1), make(chan error, 1)
	stored := w.onceStored(manualEnd, func() {
		go func() { message <- w.m.StartByMessage(job) }()
		if !settle() {
			t.Error("die Goroutinen kommen im Fenster nicht zur Ruhe")
		}

		go func() { manual <- w.m.StartNow(job, "Bea") }()
		if !settle() {
			t.Error("die Goroutinen kommen im Fenster nicht zur Ruhe")
		}

		// the message has seen an active scheduler; its next look finds a disabled one, after StartNow waits again
		opts, _ := w.m.Options(job)
		opts.Defaults.Disabled = true
		if err := w.m.Update(opts); err != nil {
			t.Error(err)
		}

		hook := func(string) { settle() }
		w.onSettingsRead.Store(&hook)
	})

	inv.finish <- nil
	<-stored
	if err := returns(t, "StartNow", func() error { return <-manual }); err != nil {
		t.Fatal(err)
	}

	if err := returns(t, "StartByMessage", func() error { return <-message }); !errors.Is(err, scheduler.ErrPaused) && !errors.Is(err, scheduler.ErrRunning) {
		t.Fatalf("abgelehnt erwartet: %v", err)
	}

	w.onSettingsRead.Store(nil)
	p.next(t).finish <- nil
	w.ended(job, 2)
}

// TestPauseNextToStartByMessage calls both at the same time, again and again: either the run has begun, when the pause
// returns, or the message is refused, and no run follows the pause.
//
// Zusagen: R-SCHEDULE-PLAN-MESSAGE, R-SCHEDULE-PAUSE, R-DEC-SCHEDULE-NAGO
func TestPauseNextToStartByMessage(t *testing.T) {
	for _, h := range halts {
		t.Run(h.name, func(t *testing.T) {
			w := newWorld(t, bln(2027, 6, 1, 20, 0))
			p := newProbe(w.clock)
			w.configure(manualOpts(job, p.run, keepLogs(1)))

			total, begun := 0, 0
			const rounds = 300
			for round := range rounds {
				var wg sync.WaitGroup
				start := make(chan struct{})
				var errHalt, errMessage error
				var atReturn int
				wg.Go(func() {
					<-start
					for range round % 8 * 40 {
						_ = w.clock.Now() // a varying distance
					}
					errHalt = h.halt(w.m)
					_, atReturn, _ = w.m.RunsPage(job, 0, 1)
				})
				wg.Go(func() {
					<-start
					errMessage = w.m.StartByMessage(job)
				})
				close(start)
				wg.Wait()

				if errHalt != nil {
					t.Fatal(errHalt)
				}

				want := total
				switch {
				case errMessage == nil:
					want++
					begun++
					p.next(t)
				case !errors.Is(errMessage, scheduler.ErrPaused):
					t.Fatalf("Runde %d: %v", round, errMessage)
				}

				if atReturn != want {
					t.Fatalf("Runde %d: %d Läufe bei der Rückkehr von %s, am Ende %d, StartByMessage: %v", round, atReturn, h.name, want, errMessage)
				}

				total = len(w.ended(job, want))
				p.none(t)
				if err := h.undo(w.m); err != nil {
					t.Fatal(err)
				}
			}

			t.Logf("%d von %d Läufen begannen vor %s", begun, rounds, h.name)
		})
	}
}
