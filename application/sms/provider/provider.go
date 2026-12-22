// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package provider

import (
	"errors"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/sms/message"
	"go.wdy.de/nago/auth"
)

type ID string

var (
	// ErrRejected tells that the provider has not accepted a message and will never do so, e.g. because of an invalid
	// recipient, thus it is pointless to try it again.
	ErrRejected = errors.New("sms rejected by provider")

	// ErrNotSent tells that the provider has definitely not accepted a message, e.g. because it is not reachable or too
	// busy. The message may be sent again without the risk of a duplicate.
	ErrNotSent = errors.New("sms not sent")
)

type Provider interface {
	// Send hands the message over to the provider and returns its identifier at the provider. The reference is a unique
	// name for the message, see also [Provider.Find]. An error is either an [ErrRejected], an [ErrNotSent] or
	// otherwise means that it is unknown whether the message has been accepted.
	Send(subject auth.Subject, reference string, sms message.SendRequested) (message.ID, error)

	// Find returns the identifier of the message, which has been accepted with exactly the given reference. It must
	// return an error, if that cannot be told for sure, because none causes that the message is sent again.
	Find(subject auth.Subject, reference string) (option.Opt[message.ID], error)

	Name() string
	Identity() ID
}
