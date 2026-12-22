// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package sms

import (
	"fmt"

	"go.wdy.de/nago/application/sms/message"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/eventstore"
)

func newSend(d *dispatcher) Send {
	return func(subject auth.Subject, sms message.SendRequested, opts SendOptions) (message.ID, error) {
		if err := subject.Audit(PermSend); err != nil {
			return "", err
		}

		validFor := sms.ValidFor
		if validFor <= 0 || opts.NoQueue {
			validFor = message.DefaultValidity
		}

		now := d.now()
		msg := message.SMS{
			ID:           message.ID(eventstore.NewID()),
			Status:       message.StatusQueued,
			ProviderHint: sms.ProviderHint,
			Recipient:    sms.Recipient,
			Originator:   sms.Originator,
			Body:         sms.Body,
			NoQueue:      opts.NoQueue,
			CreatedAt:    unixOf(now),
			ExpiresAt:    unixOf(now.Add(validFor)),
		}

		if !opts.NoQueue {
			if err := d.repo.Save(msg); err != nil {
				return "", fmt.Errorf("cannot queue sms: %w", err)
			}

			d.wake()

			return msg.ID, nil
		}

		prov, ok := pickProvider(d.providers, sms.ProviderHint)
		if !ok {
			return "", errNoProvider
		}

		msg, err := d.attempt(prov, msg, d.repo.Save)
		d.save(msg)
		if err != nil {
			return "", err
		}

		return msg.ID, nil
	}
}
