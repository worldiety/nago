// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package message

import (
	"strconv"
	"strings"

	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/xtime"
)

type Repository data.Repository[SMS, ID]

type SMS struct {
	ID ID `json:"id"`

	Status          Status `json:"status"`
	Provider        string `json:"sendBy"`             // Provider is the provider.ID of the latest attempt, whose type would cause a cycle
	ProviderMessage ID     `json:"sendByID,omitempty"` // provider may returns his own ID, whatever that is

	// Reference is the unique name of this message at the provider. Every attempt uses the same, so that a provider can
	// be asked, whether an attempt with an unknown outcome has been accepted.
	Reference string `json:"reference,omitempty"`

	// LastError explains the failure or why the message still waits.
	LastError string `json:"lastError,omitempty"`

	// Attempts counts how often the message has been handed over to a provider.
	Attempts int `json:"attempts,omitempty"`

	// NoQueue is set for a message, which has been sent with exactly one attempt and must never be sent again.
	NoQueue bool `json:"noQueue,omitempty"`

	// ProviderHint allows to narrow the wanted provider, e.g. for specific originator signatures or credit accounts.
	// See [SendRequested.ProviderHint].
	ProviderHint string

	// Recipients for this message.
	Recipient MSISDN `json:"recipients,omitempty"`

	// Originator of the message
	Originator Originator `json:"originator,omitempty"`

	// Body is the actual message. Usually limited to 160 bytes, less for unicode. Depending on the provider,
	// a longer body may be split and send using 2-10 distinct SMS. Note, that each one causes additional costs.
	Body string `json:"body,omitempty"`

	CreatedAt xtime.UnixMilliseconds `json:"createdAt,omitempty"`
	SendAt    xtime.UnixMilliseconds `json:"sendAt,omitempty"`

	FailedAt xtime.UnixMilliseconds `json:"failedAt,omitempty"`

	// NextAttemptAt is the earliest time to care again about a waiting message.
	NextAttemptAt xtime.UnixMilliseconds `json:"nextAttemptAt,omitempty"`

	// ExpiresAt is the time, after which a waiting message is not sent anymore. Only messages of former versions have
	// none.
	ExpiresAt xtime.UnixMilliseconds `json:"expiresAt,omitempty"`
}

// MSISDN is a special number format like 49179555111XXX.
type MSISDN int64

func NewMSISDN(str string) (MSISDN, error) {
	str = strings.TrimSpace(str)
	if strings.HasPrefix(str, "+") {
		str = str[1:]
	}

	str = strings.ReplaceAll(str, " ", "")
	i, err := strconv.ParseInt(str, 10, 64)
	return MSISDN(i), err
}

func (s MSISDN) String() string {
	return strconv.FormatInt(int64(s), 10)
}

// Originator is limited to 11 alphanumeric chars or max 14 digits. Not all providers support the inclusion of
// a custom sender.
type Originator string

type ID string

type Status string

const (
	// StatusQueued is a message, which waits for its first or next attempt.
	StatusQueued Status = "queued"
	// StatusUnconfirmed is a message, which has been handed over to a provider, but whose outcome is not known, e.g.
	// because the connection broke. The provider is asked for it, before it may be sent again.
	StatusUnconfirmed Status = "unconfirmed"
	// StatusSent is a message, which has been accepted by a provider.
	StatusSent Status = "sent"
	// StatusFailed is a message, which is not sent (again), see [SMS.LastError].
	StatusFailed Status = "failed"
)

func (s SMS) Identity() ID {
	return s.ID
}
