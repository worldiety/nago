// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package mail

import (
	"fmt"
	"net/mail"
	"slices"
	"strings"
)

// reservedDomains are domains for tests and documentation, see RFC 2606, and example.de, which is common in
// German tests. Their subdomains are reserved as well.
var reservedDomains = []string{"example.com", "example.net", "example.org", "example.de"}

// reservedTLDs are the top-level domains for tests and documentation, see RFC 2606 and RFC 6761.
var reservedTLDs = []string{"test", "example", "invalid", "localhost"}

// testAddressReason returns a non-empty reason, if the address can never be delivered, because it is a typical
// address of tests and development: its domain has no top-level domain, e.g. admin@localhost, or is reserved
// for tests and documentation, e.g. erika@example.com. An address without a domain at all is no test address but
// invalid, which the transport rejects.
func testAddressReason(address string) string {
	address = strings.ToLower(strings.TrimSpace(address))
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return ""
	}

	domain := strings.TrimSuffix(address[at+1:], ".")
	if !strings.Contains(domain, ".") {
		return fmt.Sprintf("test address: %s has no top-level domain and is never delivered", address)
	}

	for _, reserved := range reservedDomains {
		if domain == reserved || strings.HasSuffix(domain, "."+reserved) {
			return fmt.Sprintf("test address: %s is reserved for tests and documentation and is never delivered", address)
		}
	}

	if slices.Contains(reservedTLDs, domain[strings.LastIndex(domain, ".")+1:]) {
		return fmt.Sprintf("test address: %s is reserved for tests and documentation and is never delivered", address)
	}

	return ""
}

// testRecipientReason returns the reason of [testAddressReason] for the first recipient of the mail, which can
// never be delivered. The whole mail is not sent then, just like a permanent rejection of a single recipient by
// the SMTP server fails the whole mail.
func testRecipientReason(m Mail) string {
	for _, list := range [][]mail.Address{m.To, m.CC, m.BCC} {
		for _, rcpt := range list {
			if reason := testAddressReason(rcpt.Address); reason != "" {
				return reason
			}
		}
	}

	return ""
}
