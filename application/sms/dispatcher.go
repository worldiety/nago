// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package sms

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/sms/message"
	"go.wdy.de/nago/application/sms/provider"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/std/concurrent"
	"go.wdy.de/nago/pkg/xtime"
)

const (
	// dispatchInterval is the time between two runs, if nothing wakes up the dispatcher.
	dispatchInterval = time.Minute

	// maxBackoff limits the time between two attempts of the same message, which doubles with each attempt.
	maxBackoff = time.Hour

	// confirmDelay is the time, after which a provider is asked for a message with an unknown outcome. It must be longer
	// than an attempt may last, because a message is unconfirmed as long as its attempt is running.
	confirmDelay = 2 * time.Minute

	// retentionSent and retentionFailed tell how long the history of the messages is kept, which contains the numbers and
	// texts of people.
	retentionSent   = 7 * 24 * time.Hour
	retentionFailed = 30 * 24 * time.Hour
)

var errNoProvider = fmt.Errorf("%w: no provider available", provider.ErrNotSent)

// dispatcher sends the queued messages in the background. There is exactly one record per message: it is unconfirmed
// before it is handed over to a provider, so that a crash of the process does not cause a duplicate.
type dispatcher struct {
	repo      message.Repository
	providers *concurrent.RWMap[provider.ID, provider.Provider]
	now       func() time.Time
	wakeup    chan struct{}

	// saving guards a deletion against a message, which is stored again after it has been sent.
	saving sync.Mutex
}

func newDispatcher(repo message.Repository, providers *concurrent.RWMap[provider.ID, provider.Provider]) *dispatcher {
	return &dispatcher{repo: repo, providers: providers, now: time.Now, wakeup: make(chan struct{}, 1)}
}

// wake triggers a run without waiting for it.
func (d *dispatcher) wake() {
	select {
	case d.wakeup <- struct{}{}:
	default:
	}
}

func (d *dispatcher) loop(ctx context.Context) {
	ticker := time.NewTicker(dispatchInterval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		d.runOnce(ctx)

		select {
		case <-ctx.Done():
		case <-ticker.C:
		case <-d.wakeup:
		}
	}
}

// runOnce removes the outdated messages and cares about all which are due, the oldest first.
func (d *dispatcher) runOnce(ctx context.Context) {
	var due, outdated []message.ID
	for sms, err := range d.repo.All() {
		if err != nil {
			slog.Error("failed to load sms from repository", "err", err.Error())
			continue
		}

		switch now := d.now(); {
		case isOutdated(sms, now):
			outdated = append(outdated, sms.ID)
		case isDue(sms, now):
			due = append(due, sms.ID)
		}
	}

	for _, id := range outdated {
		if err := d.delete(id); err != nil {
			slog.Error("failed to delete sms from repository", "err", err.Error())
		}
	}

	if len(outdated) > 0 {
		slog.Info("purged sms from history after retention period", "count", len(outdated))
	}

	slices.Sort(due)
	var unavailable unavailableProviders
	for _, id := range due {
		if ctx.Err() != nil {
			return
		}

		// it may have been deleted in the meantime
		optSMS, err := d.repo.FindByID(id)
		if err != nil {
			slog.Error("failed to load sms from repository", "err", err.Error())
			continue
		}

		if optSMS.IsNone() {
			continue
		}

		d.process(optSMS.Unwrap(), &unavailable)
	}
}

// unavailableProviders are not used for further messages of the same run, otherwise each of them would have to wait for
// a timeout. Both are independent, because a provider, which cannot tell about former messages, may still send new ones.
type unavailableProviders struct {
	send, find []provider.ID
}

func isOutdated(sms message.SMS, now time.Time) bool {
	switch sms.Status {
	case message.StatusSent:
		return now.Sub(timeOf(sms.SendAt)) > retentionSent
	case message.StatusFailed:
		return !isLegacy(sms) && now.Sub(timeOf(sms.FailedAt)) > retentionFailed
	default:
		return false
	}
}

func isDue(sms message.SMS, now time.Time) bool {
	switch sms.Status {
	case message.StatusSent:
		return false
	case message.StatusFailed:
		return isLegacy(sms)
	default:
		return !now.Before(timeOf(sms.NextAttemptAt))
	}
}

// isLegacy tells, whether the message has been stored by a former version, for which a failed message was a waiting one.
func isLegacy(sms message.SMS) bool {
	return sms.ExpiresAt == 0
}

// process cares about a waiting message.
func (d *dispatcher) process(sms message.SMS, unavailable *unavailableProviders) {
	if isLegacy(sms) {
		sms.ExpiresAt = unixOf(timeOf(sms.CreatedAt).Add(message.DefaultValidity))
		sms.Status = message.StatusQueued
	}

	if sms.Status == message.StatusUnconfirmed {
		id := provider.ID(sms.Provider)
		if slices.Contains(unavailable.find, id) {
			return
		}

		var err error
		if sms, err = d.confirm(sms); err != nil {
			unavailable.find = append(unavailable.find, id)
		}

		if sms.Status != message.StatusQueued {
			d.save(sms)
			return
		}
	}

	if d.isExpired(sms) {
		d.save(d.fail(sms, "expired before it could be sent"))
		return
	}

	prov, ok := pickProvider(d.providers, sms.ProviderHint)
	if !ok {
		// there is nothing to save again and again, because a new provider wakes up the dispatcher
		if sms.LastError != errNoProvider.Error() {
			sms.LastError = errNoProvider.Error()
			d.save(sms)
		}

		return
	}

	if slices.Contains(unavailable.send, prov.Identity()) {
		return
	}

	sms, err := d.attempt(prov, sms, d.update)
	if err != nil && !errors.Is(err, provider.ErrRejected) && !errors.Is(err, errDeleted) {
		unavailable.send = append(unavailable.send, prov.Identity())
	}

	d.save(sms)
}

// attempt hands the message over to the provider, after store has saved that. The returned message contains the outcome,
// but is not yet saved.
func (d *dispatcher) attempt(prov provider.Provider, sms message.SMS, store func(message.SMS) error) (message.SMS, error) {
	if sms.Reference == "" {
		sms.Reference = data.RandIdent[string]()
	}

	sms.Provider = string(prov.Identity())
	sms.Attempts++
	sms.Status = message.StatusUnconfirmed
	sms.LastError = ""
	sms.NextAttemptAt = unixOf(d.now().Add(confirmDelay))
	if err := store(sms); err != nil {
		// nobody could tell after a crash, that the message has been sent
		err = fmt.Errorf("%w: cannot save sms: %w", provider.ErrNotSent, err)
		return d.notSent(sms, err), err
	}

	id, err := prov.Send(user.SU(), sms.Reference, message.SendRequested{
		ProviderHint: sms.ProviderHint,
		Recipient:    sms.Recipient,
		Originator:   sms.Originator,
		Body:         sms.Body,
	})

	if err == nil {
		return d.sent(sms, id), nil
	}

	slog.Error("failed to send sms", "id", sms.ID, "provider", sms.Provider, "attempt", sms.Attempts, "err", err.Error())

	switch {
	case errors.Is(err, provider.ErrRejected):
		sms = d.fail(sms, err.Error())
	case errors.Is(err, provider.ErrNotSent):
		sms = d.notSent(sms, err)
	default:
		sms.LastError = err.Error()
		sms.NextAttemptAt = unixOf(d.now().Add(max(confirmDelay, backoff(sms.Attempts))))
	}

	return sms, err
}

// confirm asks the provider for the outcome of the latest attempt. The message is queued again, if it has not been
// accepted, or still unconfirmed, if the provider does not tell.
func (d *dispatcher) confirm(sms message.SMS) (message.SMS, error) {
	optID, err := d.find(sms)
	if err != nil {
		slog.Error("failed to find out, whether an sms has been sent", "id", sms.ID, "provider", sms.Provider, "err", err.Error())
		if d.isExpired(sms) {
			return d.fail(sms, "it is unknown whether the sms has been sent: "+err.Error()), err
		}

		sms.LastError = err.Error()
		sms.NextAttemptAt = unixOf(d.now().Add(max(confirmDelay, backoff(sms.Attempts))))
		return sms, err
	}

	if optID.IsSome() {
		return d.sent(sms, optID.Unwrap()), nil
	}

	if sms.NoQueue {
		return d.fail(sms, cmp.Or(sms.LastError, "the provider does not know the sms")), nil
	}

	sms.Status = message.StatusQueued
	return sms, nil
}

func (d *dispatcher) find(sms message.SMS) (option.Opt[message.ID], error) {
	prov, ok := d.providers.Get(provider.ID(sms.Provider))
	if !ok {
		return option.None[message.ID](), fmt.Errorf("provider %s of the latest attempt is not available", sms.Provider)
	}

	return prov.Find(user.SU(), sms.Reference)
}

// notSent queues the message for the next attempt, if it may have any.
func (d *dispatcher) notSent(sms message.SMS, err error) message.SMS {
	if sms.NoQueue {
		return d.fail(sms, err.Error())
	}

	sms.Status = message.StatusQueued
	sms.LastError = err.Error()
	sms.NextAttemptAt = unixOf(d.now().Add(backoff(sms.Attempts)))

	return sms
}

func (d *dispatcher) sent(sms message.SMS, id message.ID) message.SMS {
	slog.Info("sms sent successfully", "id", sms.ID, "provider", sms.Provider)
	sms.Status = message.StatusSent
	sms.ProviderMessage = id
	sms.SendAt = unixOf(d.now())
	sms.LastError = ""
	sms.NextAttemptAt = 0

	return sms
}

// fail gives up. The reason keeps the error of the latest attempt, if there is any.
func (d *dispatcher) fail(sms message.SMS, reason string) message.SMS {
	if sms.LastError != "" && sms.LastError != reason {
		reason += ", latest error: " + sms.LastError
	}

	slog.Error("sms failed and is not sent anymore", "id", sms.ID, "reason", reason)
	sms.Status = message.StatusFailed
	sms.FailedAt = unixOf(d.now())
	sms.LastError = reason
	sms.NextAttemptAt = 0

	return sms
}

// errDeleted tells that a message has been deleted in the meantime.
var errDeleted = errors.New("sms has been deleted")

// update saves the message, unless it has been deleted in the meantime, which it reports as [errDeleted].
func (d *dispatcher) update(sms message.SMS) error {
	d.saving.Lock()
	defer d.saving.Unlock()

	optSMS, err := d.repo.FindByID(sms.ID)
	if err != nil {
		return err
	}

	if optSMS.IsNone() {
		return errDeleted
	}

	return d.repo.Save(sms)
}

func (d *dispatcher) save(sms message.SMS) {
	if err := d.update(sms); err != nil && !errors.Is(err, errDeleted) {
		slog.Error("failed to save sms to repository", "id", sms.ID, "err", err.Error())
	}
}

func (d *dispatcher) delete(id message.ID) error {
	d.saving.Lock()
	defer d.saving.Unlock()

	return d.repo.DeleteByID(id)
}

func (d *dispatcher) isExpired(sms message.SMS) bool {
	return d.now().After(timeOf(sms.ExpiresAt))
}

// pickProvider returns the provider, whose ID or name equals the hint, or the first one in the order of the names.
func pickProvider(providers *concurrent.RWMap[provider.ID, provider.Provider], hint string) (provider.Provider, bool) {
	var candidates []provider.Provider
	for _, prov := range providers.All() {
		candidates = append(candidates, prov)
	}

	if len(candidates) == 0 {
		return nil, false
	}

	slices.SortFunc(candidates, func(a, b provider.Provider) int {
		return cmp.Or(cmp.Compare(a.Name(), b.Name()), cmp.Compare(a.Identity(), b.Identity()))
	})

	if hint == "" {
		return candidates[0], true
	}

	for _, matches := range []func(provider.Provider) bool{
		func(p provider.Provider) bool { return string(p.Identity()) == hint },
		func(p provider.Provider) bool { return p.Name() == hint },
	} {
		if i := slices.IndexFunc(candidates, matches); i >= 0 {
			return candidates[i], true
		}
	}

	slog.Warn("no sms provider matches the hint, using another one", "hint", hint, "provider", candidates[0].Name())
	return candidates[0], true
}

// backoff returns the time to wait after the given amount of attempts.
func backoff(attempts int) time.Duration {
	wait := dispatchInterval
	for range attempts - 1 {
		if wait *= 2; wait >= maxBackoff {
			return maxBackoff
		}
	}

	return wait
}

func timeOf(t xtime.UnixMilliseconds) time.Time {
	return time.UnixMilli(int64(t))
}

func unixOf(t time.Time) xtime.UnixMilliseconds {
	return xtime.UnixMilliseconds(t.UnixMilli())
}
