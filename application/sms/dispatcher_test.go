// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package sms

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/secret"
	"go.wdy.de/nago/application/sms/message"
	"go.wdy.de/nago/application/sms/provider"
	"go.wdy.de/nago/application/sms/provider/spryng"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob/mem"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/std/concurrent"
)

var errUnclear = errors.New("connection reset by peer")

// fakeProvider answers with the given errors in order and then accepts everything.
type fakeProvider struct {
	id       provider.ID
	name     string
	errs     []error
	accepts  bool // accepts tells, whether a message with an unclear outcome has been accepted nevertheless
	findErr  error
	finds    int
	onFind   func()
	sent     []string // sent are the references of all attempts
	accepted map[string]message.ID
	onSend   func()
}

func (p *fakeProvider) Send(_ auth.Subject, reference string, _ message.SendRequested) (message.ID, error) {
	p.sent = append(p.sent, reference)
	if p.onSend != nil {
		p.onSend()
	}

	var err error
	if len(p.errs) > 0 {
		err, p.errs = p.errs[0], p.errs[1:]
	}

	if err == nil || p.accepts && errors.Is(err, errUnclear) {
		if p.accepted == nil {
			p.accepted = map[string]message.ID{}
		}

		p.accepted[reference] = message.ID(fmt.Sprintf("%s-%d", p.id, len(p.sent)))
	}

	return p.accepted[reference], err
}

func (p *fakeProvider) Find(_ auth.Subject, reference string) (option.Opt[message.ID], error) {
	p.finds++
	if p.onFind != nil {
		p.onFind()
	}

	if p.findErr != nil {
		return option.None[message.ID](), p.findErr
	}

	if id, ok := p.accepted[reference]; ok {
		return option.Some(id), nil
	}

	return option.None[message.ID](), nil
}

func (p *fakeProvider) Name() string          { return p.name }
func (p *fakeProvider) Identity() provider.ID { return p.id }

type fixture struct {
	*dispatcher
	t    *testing.T
	time time.Time
	send Send
}

func newFixture(t *testing.T, providers ...*fakeProvider) *fixture {
	t.Helper()
	var m concurrent.RWMap[provider.ID, provider.Provider]
	for _, p := range providers {
		m.Put(p.id, p)
	}

	f := &fixture{t: t, time: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)}
	f.dispatcher = newDispatcher(json.NewSloppyJSONRepository[message.SMS, message.ID](mem.NewBlobStore("sms")), &m)
	f.dispatcher.now = func() time.Time { return f.time }
	f.send = newSend(f.dispatcher)

	return f
}

func (f *fixture) queue(sms message.SendRequested) message.ID {
	f.t.Helper()
	id, err := f.send(user.SU(), sms, SendOptions{})
	if err != nil {
		f.t.Fatal(err)
	}

	return id
}

// run lets the dispatcher run once a minute for the given time.
func (f *fixture) run(d time.Duration) {
	for end := f.time.Add(d); f.time.Before(end); f.time = f.time.Add(time.Minute) {
		f.runOnce(context.Background())
	}
}

// only returns the single stored message.
func (f *fixture) only() message.SMS {
	f.t.Helper()
	var all []message.SMS
	for sms, err := range f.repo.All() {
		if err != nil {
			f.t.Fatal(err)
		}

		all = append(all, sms)
	}

	if len(all) != 1 {
		f.t.Fatalf("expected exactly one stored message, got %+v", all)
	}

	return all[0]
}

func hello() message.SendRequested {
	return message.SendRequested{Recipient: 491701234567, Originator: "test", Body: "hello"}
}

// TestQueue: Send only queues, and one record tells the state of the message from the beginning to the end.
func TestQueue(t *testing.T) {
	tests := []struct {
		name     string
		prov     fakeProvider
		sms      message.SendRequested
		run      time.Duration
		status   message.Status
		attempts int
		err      string
	}{
		{name: "accepted", run: time.Minute, status: message.StatusSent, attempts: 1},
		{name: "rejected", prov: fakeProvider{errs: []error{provider.ErrRejected}}, run: 48 * time.Hour,
			status: message.StatusFailed, attempts: 1, err: "rejected"},
		{name: "busy, waits for the next attempt", prov: fakeProvider{errs: []error{provider.ErrNotSent}}, run: time.Minute,
			status: message.StatusQueued, attempts: 1, err: "not sent"},
		{name: "busy, then accepted", prov: fakeProvider{errs: []error{provider.ErrNotSent, provider.ErrNotSent}}, run: time.Hour,
			status: message.StatusSent, attempts: 3},
		{name: "never available", prov: fakeProvider{errs: slices.Repeat([]error{provider.ErrNotSent}, 9999)}, run: 72 * time.Hour,
			status: message.StatusFailed, attempts: 29, err: "expired before it could be sent, latest error: sms not sent"},
		{name: "never available, with an own validity", prov: fakeProvider{errs: slices.Repeat([]error{provider.ErrNotSent}, 9999)},
			sms: message.SendRequested{ValidFor: 5 * time.Minute}, run: 72 * time.Hour,
			status: message.StatusFailed, attempts: 3, err: "expired"},
		{name: "unclear, not yet confirmed", prov: fakeProvider{errs: []error{errUnclear}, accepts: true}, run: 2 * time.Minute,
			status: message.StatusUnconfirmed, attempts: 1, err: "reset"},
		{name: "unclear, but accepted", prov: fakeProvider{errs: []error{errUnclear}, accepts: true}, run: 48 * time.Hour,
			status: message.StatusSent, attempts: 1},
		{name: "unclear and not accepted", prov: fakeProvider{errs: []error{errUnclear}}, run: 48 * time.Hour,
			status: message.StatusSent, attempts: 2},
		{name: "unclear, and the provider never tells", prov: fakeProvider{errs: []error{errUnclear}, findErr: errors.New("down")},
			run: 72 * time.Hour, status: message.StatusFailed, attempts: 1, err: "unknown whether"},
		{name: "unclear, not accepted and expired", prov: fakeProvider{errs: []error{errUnclear}},
			sms: message.SendRequested{ValidFor: time.Minute}, run: 48 * time.Hour,
			status: message.StatusFailed, attempts: 1, err: "expired"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, &tt.prov)
			id := f.queue(tt.sms)
			if sms := f.only(); sms.ID != id || sms.Status != message.StatusQueued || len(tt.prov.sent) != 0 {
				t.Fatalf("Send must only queue, got %+v after %d attempts", sms, len(tt.prov.sent))
			}

			f.run(tt.run)
			sms := f.only()
			if sms.ID != id || sms.Status != tt.status || sms.Attempts != tt.attempts || len(tt.prov.sent) != tt.attempts {
				t.Fatalf("expected %s after %d attempts, got %+v after %d", tt.status, tt.attempts, sms, len(tt.prov.sent))
			}

			if !strings.Contains(sms.LastError, tt.err) || tt.err == "" && sms.LastError != "" {
				t.Fatalf("expected the error %q, got %q", tt.err, sms.LastError)
			}

			if refs := slices.Compact(slices.Clone(tt.prov.sent)); len(refs) != 1 || refs[0] != sms.Reference || len(refs[0]) < 16 {
				t.Fatalf("expected the same unique reference for all attempts, got %v and %q", tt.prov.sent, sms.Reference)
			}

			if sms.Status == message.StatusSent && (sms.ProviderMessage != tt.prov.accepted[sms.Reference] || sms.SendAt < sms.CreatedAt) {
				t.Fatalf("unexpected message of the provider: %+v", sms)
			}
		})
	}
}

// TestNoQueue: the message is sent with a single attempt, whatever happens, but its record tells the outcome.
func TestNoQueue(t *testing.T) {
	tests := []struct {
		name        string
		prov        fakeProvider
		err         error
		first, last message.Status
	}{
		{"accepted", fakeProvider{}, nil, message.StatusSent, message.StatusSent},
		{"rejected", fakeProvider{errs: []error{provider.ErrRejected}}, provider.ErrRejected, message.StatusFailed, message.StatusFailed},
		{"busy", fakeProvider{errs: []error{provider.ErrNotSent}}, provider.ErrNotSent, message.StatusFailed, message.StatusFailed},
		{"unclear, but accepted", fakeProvider{errs: []error{errUnclear}, accepts: true}, errUnclear, message.StatusUnconfirmed, message.StatusSent},
		{"unclear and not accepted", fakeProvider{errs: []error{errUnclear}}, errUnclear, message.StatusUnconfirmed, message.StatusFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, &tt.prov)
			id, err := f.send(user.SU(), hello(), SendOptions{NoQueue: true})
			if !errors.Is(err, tt.err) {
				t.Fatalf("expected the error %v, got %v", tt.err, err)
			}

			sms := f.only()
			if sms.Status != tt.first || err == nil && sms.ID != id {
				t.Fatalf("expected %s, got %+v", tt.first, sms)
			}

			f.run(48 * time.Hour)
			if sms := f.only(); sms.Status != tt.last || len(tt.prov.sent) != 1 {
				t.Fatalf("expected %s after a single attempt, got %+v after %d", tt.last, sms, len(tt.prov.sent))
			}
		})
	}

	if _, err := newFixture(t).send(user.SU(), hello(), SendOptions{NoQueue: true}); !errors.Is(err, provider.ErrNotSent) {
		t.Fatalf("expected an error without a provider, got %v", err)
	}
}

// TestCrash: a message, whose attempt never ended, is not sent again, if the provider knows it.
func TestCrash(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		prov := &fakeProvider{id: "p"}
		f := newFixture(t, prov)
		f.queue(hello())

		var crashed message.SMS
		prov.onSend = func() { crashed = f.only() }
		f.run(time.Minute)
		if crashed.Status != message.StatusUnconfirmed || crashed.Provider != "p" || crashed.Reference != prov.sent[0] {
			t.Fatalf("the record does not tell about the running attempt: %+v", crashed)
		}

		if !accepted {
			prov.accepted = nil
		}

		if err := f.repo.Save(crashed); err != nil {
			t.Fatal(err)
		}

		f.run(time.Hour)
		want := 1
		if !accepted {
			want = 2
		}

		if sms := f.only(); sms.Status != message.StatusSent || len(prov.sent) != want {
			t.Fatalf("accepted %v: expected %d attempts, got %d and %+v", accepted, want, len(prov.sent), sms)
		}
	}
}

// TestLegacy: a former version stored failed messages, which were still waiting, without an expiry.
func TestLegacy(t *testing.T) {
	tests := []struct {
		age      time.Duration
		status   message.Status
		want     message.Status
		attempts int
	}{
		{time.Hour, message.StatusQueued, message.StatusSent, 1},
		{time.Hour, message.StatusFailed, message.StatusSent, 1},
		{25 * time.Hour, message.StatusQueued, message.StatusFailed, 0},
		{25 * time.Hour, message.StatusFailed, message.StatusFailed, 0},
		{25 * time.Hour, message.StatusSent, message.StatusSent, 0},
		{99 * 24 * time.Hour, message.StatusFailed, message.StatusFailed, 0}, // still visible, before it is removed
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s/%v", tt.status, tt.age), func(t *testing.T) {
			prov := &fakeProvider{}
			f := newFixture(t, prov)
			at := unixOf(f.time.Add(-tt.age))
			sms := message.SMS{ID: "a", Status: tt.status, CreatedAt: at}
			if tt.status == message.StatusSent {
				sms.SendAt = at
			}

			if tt.want == message.StatusSent && tt.attempts > 0 {
				// without a provider it still waits
				empty := newFixture(t)
				if err := empty.repo.Save(sms); err != nil {
					t.Fatal(err)
				}

				empty.run(time.Minute)
				if sms := empty.only(); sms.Status != message.StatusQueued || sms.ExpiresAt == 0 {
					t.Fatalf("expected a queued message, got %+v", sms)
				}
			}

			if err := f.repo.Save(sms); err != nil {
				t.Fatal(err)
			}

			f.run(time.Hour)
			if sms := f.only(); sms.Status != tt.want || len(prov.sent) != tt.attempts {
				t.Fatalf("expected %s after %d attempts, got %+v after %d", tt.want, tt.attempts, sms, len(prov.sent))
			}
		})
	}
}

// TestRetention: the history is removed, but never a waiting message.
func TestRetention(t *testing.T) {
	f := newFixture(t, &fakeProvider{})
	f.queue(hello())
	f.run(7 * 24 * time.Hour)
	f.only()
	f.run(time.Hour)
	if n, err := f.repo.Count(); err != nil || n != 0 {
		t.Fatalf("a sent message is kept for too long: %d %v", n, err)
	}

	f = newFixture(t, &fakeProvider{errs: []error{provider.ErrRejected}})
	f.queue(hello())
	f.run(30 * 24 * time.Hour)
	f.only()
	f.run(time.Hour)
	if n, err := f.repo.Count(); err != nil || n != 0 {
		t.Fatalf("a failed message is kept for too long: %d %v", n, err)
	}

	f = newFixture(t)
	f.queue(message.SendRequested{ValidFor: 60 * 24 * time.Hour})
	f.run(59 * 24 * time.Hour)
	if sms := f.only(); sms.Status != message.StatusQueued || !strings.Contains(sms.LastError, "no provider") {
		t.Fatalf("unexpected message without a provider: %+v", sms)
	}
}

// TestDeletedWhileSending: a message, which an administrator deletes, does not come back.
func TestDeletedWhileSending(t *testing.T) {
	prov := &fakeProvider{errs: []error{provider.ErrNotSent}}
	f := newFixture(t, prov)
	id := f.queue(hello())
	prov.onSend = func() {
		if err := f.repo.DeleteByID(id); err != nil {
			t.Fatal(err)
		}
	}

	f.run(time.Hour)
	if n, err := f.repo.Count(); err != nil || n != 0 || len(prov.sent) != 1 {
		t.Fatalf("expected no message, got %d %v after %d attempts", n, err, len(prov.sent))
	}
}

// TestUnavailableProvider: an unavailable provider costs one timeout per run and not one per message.
func TestUnavailableProvider(t *testing.T) {
	broken := &fakeProvider{id: "1", name: "broken", errs: slices.Repeat([]error{errUnclear}, 9999), findErr: errUnclear}
	works := &fakeProvider{id: "2", name: "works"}
	f := newFixture(t, broken, works)
	for range 5 {
		f.queue(message.SendRequested{ProviderHint: "broken"})
		f.queue(message.SendRequested{ProviderHint: "works"})
	}

	f.runOnce(context.Background())
	if len(broken.sent) != 1 || len(works.sent) != 5 {
		t.Fatalf("expected 1 and 5 attempts, got %d and %d", len(broken.sent), len(works.sent))
	}
}

// TestUnavailableFind: a provider, which cannot tell about former messages, still sends the new ones.
func TestUnavailableFind(t *testing.T) {
	prov := &fakeProvider{id: "p", findErr: errUnclear}
	f := newFixture(t, prov)
	for _, id := range []message.ID{"1", "2", "3"} {
		if err := f.repo.Save(message.SMS{ID: id, Status: message.StatusUnconfirmed, Provider: "p", Reference: string(id), ExpiresAt: unixOf(f.time.Add(time.Hour))}); err != nil {
			t.Fatal(err)
		}
	}

	f.queue(hello())
	f.queue(hello())
	f.runOnce(context.Background())
	if len(prov.sent) != 2 || prov.finds != 1 {
		t.Fatalf("expected 2 attempts and a single question, got %d and %d", len(prov.sent), prov.finds)
	}
}

// TestDeletedWhileFinding: a deleted message is not sent, although the provider does not know it.
func TestDeletedWhileFinding(t *testing.T) {
	prov := &fakeProvider{errs: []error{errUnclear}}
	f := newFixture(t, prov)
	id := f.queue(hello())
	prov.onFind = func() {
		if err := newDeleteMessageByID(f.dispatcher)(user.SU(), id); err != nil {
			t.Fatal(err)
		}
	}

	f.run(time.Hour)
	if n, err := f.repo.Count(); err != nil || n != 0 || prov.finds != 1 || len(prov.sent) != 1 {
		t.Fatalf("expected no message, got %d %v after %d attempts", n, err, len(prov.sent))
	}
}

// TestProviderRemoved: only the provider of the unclear attempt knows the outcome, so no other one sends the message.
func TestProviderRemoved(t *testing.T) {
	first, second := &fakeProvider{id: "1", name: "1", errs: []error{errUnclear}, accepts: true}, &fakeProvider{id: "2", name: "2"}
	for _, back := range []bool{true, false} {
		first.errs, first.sent = []error{errUnclear}, nil
		f := newFixture(t, first, second)
		f.queue(hello())
		f.run(time.Minute)
		f.providers.Delete("1")
		f.run(12 * time.Hour)
		if sms := f.only(); sms.Status != message.StatusUnconfirmed || !strings.Contains(sms.LastError, "not available") {
			t.Fatalf("unexpected message without its provider: %+v", sms)
		}

		want := message.StatusFailed
		if back {
			want = message.StatusSent
			f.providers.Put("1", first)
		}

		f.run(48 * time.Hour)
		if sms := f.only(); sms.Status != want || len(first.sent) != 1 || len(second.sent) != 0 {
			t.Fatalf("expected %s, got %+v after %d and %d attempts", want, sms, len(first.sent), len(second.sent))
		}
	}
}

// TestNoQueueCrash: the process ends during the single attempt, which must not cause a second one.
func TestNoQueueCrash(t *testing.T) {
	prov := &fakeProvider{}
	f := newFixture(t, prov)
	if err := f.repo.Save(message.SMS{ID: "a", Status: message.StatusUnconfirmed, NoQueue: true, Reference: "r", CreatedAt: unixOf(f.time), ExpiresAt: unixOf(f.time.Add(time.Hour))}); err != nil {
		t.Fatal(err)
	}

	f.run(time.Hour)
	if sms := f.only(); sms.Status != message.StatusFailed || len(prov.sent) != 0 || sms.LastError == "" {
		t.Fatalf("unexpected message %+v after %d attempts", sms, len(prov.sent))
	}
}

// brokenRepository cannot store messages, whose attempt is about to start.
type brokenRepository struct {
	message.Repository
}

func (r brokenRepository) Save(sms message.SMS) error {
	if sms.Status == message.StatusUnconfirmed {
		return errors.New("disk full")
	}

	return r.Repository.Save(sms)
}

// TestBrokenRepository: nothing is sent, if it cannot be remembered.
func TestBrokenRepository(t *testing.T) {
	prov := &fakeProvider{}
	f := newFixture(t, prov)
	f.repo = brokenRepository{f.repo}
	if _, err := f.send(user.SU(), hello(), SendOptions{NoQueue: true}); !errors.Is(err, provider.ErrNotSent) {
		t.Fatalf("expected an error, got %v", err)
	}

	f.queue(hello())
	f.run(time.Hour)
	if sms := f.only(); sms.Status != message.StatusQueued || !strings.Contains(sms.LastError, "disk full") || len(prov.sent) != 0 {
		t.Fatalf("unexpected message %+v after %d attempts", sms, len(prov.sent))
	}
}

// TestOrder: the oldest message is sent first.
func TestOrder(t *testing.T) {
	prov := &fakeProvider{}
	f := newFixture(t, prov)
	var ids []message.ID
	for range 20 {
		ids = append(ids, f.queue(hello()))
	}

	f.run(time.Minute)
	for i, id := range ids {
		if sms, err := f.repo.FindByID(id); err != nil || sms.Unwrap().Reference != prov.sent[i] {
			t.Fatalf("message %d has not been sent as number %d", i, i)
		}
	}
}

func TestReloadProvider(t *testing.T) {
	var secrets []secret.Secret
	var secretErr error
	var entered chan chan struct{}
	find := func(auth.Subject, group.ID) iter.Seq2[secret.Secret, error] {
		return func(yield func(secret.Secret, error) bool) {
			snapshot := slices.Clone(secrets)
			if entered != nil {
				leave := make(chan struct{})
				entered <- leave
				<-leave
			}

			for _, s := range snapshot {
				if !yield(s, nil) {
					return
				}
			}

			if secretErr != nil {
				yield(secret.Secret{}, secretErr)
			}
		}
	}

	var m concurrent.RWMap[provider.ID, provider.Provider]
	reloaded := 0
	reload := newReloadProvider(&m, find, func() { reloaded++ })
	expect := func(names ...string) {
		t.Helper()
		if err := reload(user.SU(), ReloadProviderOptions{}); err != nil {
			t.Fatal(err)
		}

		var got []string
		for _, p := range m.All() {
			got = append(got, p.Name())
		}

		slices.Sort(got)
		if !slices.Equal(got, names) {
			t.Fatalf("expected the providers %v, got %v", names, got)
		}
	}

	expect()
	a := secret.Secret{ID: "a", Credentials: spryng.Settings{Name: "a"}}
	b := secret.Secret{ID: "b", Credentials: spryng.Settings{Name: "b"}}
	secrets = []secret.Secret{a, b, {ID: "c", Credentials: secret.SMTP{Name: "no sms"}}}
	expect("a", "b")
	secrets = []secret.Secret{{ID: "a", Credentials: spryng.Settings{Name: "renamed"}}}
	expect("renamed")
	secrets, secretErr = []secret.Secret{b}, errors.New("cannot decrypt")
	expect("b", "renamed")
	secrets, secretErr = nil, nil
	expect()
	if reloaded != 5 {
		t.Fatalf("expected a notification for each reload, got %d", reloaded)
	}

	// a slow reload, which still knows a deleted secret, does not win against a later one
	secrets = []secret.Secret{a}
	entered = make(chan chan struct{})
	start := func() (done chan struct{}) {
		done = make(chan struct{})
		go func() {
			defer close(done)
			_ = reload(user.SU(), ReloadProviderOptions{})
		}()

		return done
	}

	first := start()
	leaveFirst := <-entered
	secrets = nil
	second := start()
	select {
	case leaveSecond := <-entered: // both are running, so let the later one overtake the first
		close(leaveSecond)
		<-second
		close(leaveFirst)
		<-first
	case <-time.After(50 * time.Millisecond):
		close(leaveFirst)
		<-first
		close(<-entered)
		<-second
	}

	if n := m.Len(); n != 0 {
		t.Fatalf("a deleted secret came back: %d providers", n)
	}
}

// TestUseCases checks how the parts are connected: an event queues a message, which waits for a provider.
func TestUseCases(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bus := events.NewEventBus()
	repo := json.NewSloppyJSONRepository[message.SMS, message.ID](mem.NewBlobStore("sms"))
	find := func(auth.Subject, group.ID) iter.Seq2[secret.Secret, error] {
		return func(func(secret.Secret, error) bool) {}
	}

	uc := NewUseCases(ctx, bus, find, repo)
	bus.Publish(hello())
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		for id, err := range uc.FindAllMessageIDs(user.SU()) {
			if err != nil {
				t.Fatal(err)
			}

			sms, err := uc.FindMessageByID(user.SU(), id)
			if err == nil && sms.IsSome() && strings.Contains(sms.Unwrap().LastError, "no provider") {
				if err := uc.DeleteMessageByID(user.SU(), id); err != nil {
					t.Fatal(err)
				}

				if n, err := repo.Count(); err != nil || n != 0 {
					t.Fatalf("the message has not been deleted: %d %v", n, err)
				}

				return
			}
		}

		if time.Now().After(deadline) {
			t.Fatal("the message has not been queued")
		}
	}
}

func TestPickProvider(t *testing.T) {
	for range 50 { // the order of a map is random
		var m concurrent.RWMap[provider.ID, provider.Provider]
		for _, p := range []*fakeProvider{{id: "1", name: "c"}, {id: "4", name: "a"}, {id: "3", name: "a"}, {id: "2", name: "b"}, {id: "5", name: "1"}} {
			m.Put(p.id, p)
		}

		for hint, want := range map[string]provider.ID{"": "5", "c": "1", "a": "3", "2": "2", "4": "4", "1": "1", "unknown": "5"} {
			if p, ok := pickProvider(&m, hint); !ok || p.Identity() != want {
				t.Fatalf("hint %q: expected provider %s, got %v", hint, want, p)
			}
		}
	}

	if _, ok := pickProvider(&concurrent.RWMap[provider.ID, provider.Provider]{}, ""); ok {
		t.Fatal("there is no provider")
	}
}

// TestLoop: a queued message is sent at once and does not wait for the next interval.
func TestLoop(t *testing.T) {
	prov := &fakeProvider{}
	f := newFixture(t, prov)
	sent := make(chan struct{}, 1)
	prov.onSend = func() { sent <- struct{}{} }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.loop(ctx)
	}()

	time.Sleep(20 * time.Millisecond) // the first run finds nothing
	f.queue(hello())
	select {
	case <-sent:
	case <-time.After(10 * time.Second):
		t.Fatal("the message has not been sent")
	}

	cancel()
	<-done
}
