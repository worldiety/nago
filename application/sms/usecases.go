// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package sms

import (
	"context"
	"iter"
	"log/slog"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/secret"
	"go.wdy.de/nago/application/sms/message"
	"go.wdy.de/nago/application/sms/provider"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/std/concurrent"
	"go.wdy.de/nago/pkg/xsync"
)

type ReloadProviderOptions struct {
}
type ReloadProvider func(subject auth.Subject, opts ReloadProviderOptions) error

type SendOptions struct {
	// NoQueue sends the message with exactly one attempt and waits for its outcome, instead of queueing it.
	NoQueue bool
}

// Send queues the message, which is then sent in the background, and returns its identifier without waiting for a
// provider. The outcome is found in [message.SMS.Status], see also [FindMessageByID]. A message is tried again, until it
// is sent, rejected by the provider or older than [message.SendRequested.ValidFor].
//
// With [SendOptions.NoQueue], the message is sent before Send returns. The error of a message, which has not been
// accepted, matches [provider.ErrRejected] or [provider.ErrNotSent]. With any other error of the provider, it is unknown
// whether it has been accepted, thus the caller should not just send it again.
type Send func(subject auth.Subject, sms message.SendRequested, opts SendOptions) (message.ID, error)

type FindAllMessageIDs func(subject auth.Subject) iter.Seq2[message.ID, error]

type FindMessageByID func(subject auth.Subject, id message.ID) (option.Opt[message.SMS], error)

type DeleteMessageByID func(subject auth.Subject, id message.ID) error

type UseCases struct {
	Send              Send
	ReloadProvider    ReloadProvider
	FindAllMessageIDs FindAllMessageIDs
	FindMessageByID   FindMessageByID
	DeleteMessageByID DeleteMessageByID
}

func NewUseCases(ctx context.Context, bus events.Bus, findSecrets secret.FindGroupSecrets, repo message.Repository) UseCases {
	var providers concurrent.RWMap[provider.ID, provider.Provider]
	dispatcher := newDispatcher(repo, &providers)
	sendFn := newSend(dispatcher)
	fnReload := newReloadProvider(&providers, findSecrets, dispatcher.wake)

	fnInvokeReload := func() {
		if err := fnReload(user.SU(), ReloadProviderOptions{}); err != nil {
			slog.Error("failed to reload sms providers", "err", err.Error())
		}
	}

	fnInvokeReload()

	xsync.GoFn(func() {
		dispatcher.loop(ctx)
	})

	events.SubscribeFor(bus, func(evt secret.Created) {
		fnInvokeReload()
	})

	events.SubscribeFor(bus, func(evt secret.Updated) {
		fnInvokeReload()
	})

	events.SubscribeFor(bus, func(evt secret.Deleted) {
		fnInvokeReload()
	})

	events.SubscribeFor(bus, func(evt message.SendRequested) {
		if _, err := sendFn(user.SU(), evt, SendOptions{}); err != nil {
			slog.Error("failed to send sms", "err", err.Error())
			return
		}

	})

	return UseCases{
		ReloadProvider:    fnReload,
		Send:              sendFn,
		FindAllMessageIDs: NewFindAllMessageIDs(repo),
		FindMessageByID:   NewFindMessageByID(repo),
		DeleteMessageByID: newDeleteMessageByID(dispatcher),
	}
}
