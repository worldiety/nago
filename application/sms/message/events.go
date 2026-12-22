// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package message

import "time"

// DefaultValidity is used, if [SendRequested.ValidFor] is not set.
const DefaultValidity = 24 * time.Hour

type SendRequested struct {
	// ProviderHint allows to narrow the wanted provider, e.g. for specific originator signatures or credit accounts.
	// The hint is matched against the [provider.provider.ID] or [provider.provider.Name]. Note that providers
	// are created by the according secrets shared with [group.System].
	// If empty or no match was found, the first provider in the order of the names is used.
	ProviderHint string

	// Recipient for this message.
	Recipient MSISDN `json:"recipient,omitempty"`

	// Originator of the message
	Originator Originator `json:"originator,omitempty"`

	// Body is the actual message. Usually limited to 160 bytes, less for unicode. Depending on the provider,
	// a longer body may be split and send using 2-10 distinct SMS. Note, that each one causes additional costs.
	Body string `json:"body,omitempty"`

	// ValidFor limits how long the message may wait for its dispatch, e.g. while the provider is not reachable. After
	// that, it is not sent anymore but fails, because a late message may be misleading. Zero or less means
	// [DefaultValidity]. It is ignored for a message, which is not queued.
	ValidFor time.Duration `json:"validFor,omitempty"`
}
