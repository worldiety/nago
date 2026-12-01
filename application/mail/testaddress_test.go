// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package mail

import (
	"context"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/secret"
	"go.wdy.de/nago/application/user"
)

func TestTestAddressReason(t *testing.T) {
	for _, tc := range []struct {
		address string
		test    bool
	}{
		{"admin@localhost", true},
		{"anna@firma", true},
		{"a@b", true},
		{"a@", true},
		{"Test_User_1@testuser", true},
		{"erika@example.com", true},
		{"Erika@Example.COM", true},
		{" erika@example.com. ", true},
		{"noreply@app.example.com", true},
		{"torben@example.de", true},
		{"hub@example.org", true},
		{"x@example.net", true},
		{"x@mail.test", true},
		{"x@host.localhost", true},
		{"x@foo.invalid", true},
		{"x@foo.example", true},
		{"torben@worldiety.de", false},
		{"anna@firma.de", false},
		{"x@myexample.com", false},
		{"x@example.com.de", false},
		{"not-an-address", false}, // invalid, the transport rejects it
	} {
		if got := testAddressReason(tc.address) != ""; got != tc.test {
			t.Errorf("%q: test address = %v, want %v", tc.address, got, tc.test)
		}
	}
}

// Mails to test addresses fail without an attempt, also without any transport, and fail again after a retry.
// A single test address among the recipients fails the whole mail.
func TestSchedulerFailsTestAddresses(t *testing.T) {
	for _, tc := range []struct {
		name    string
		servers []secret.SMTP
	}{
		{"with smtp", nil},
		{"without transport", []secret.SMTP{{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, log := newTestScheduler(t, ScheduleOptions{}, tc.servers...)
			now := time.Now()
			local := queue(t, repo, "local", "admin@localhost", now)
			example := queue(t, repo, "example", "erika@example.com", now)
			mixed := queue(t, repo, "mixed", "torben@worldiety.de", now)
			mixed.Mail.CC = []mail.Address{{Address: "anna@example.de"}}
			if err := repo.Save(mixed); err != nil {
				t.Fatal(err)
			}

			real := queue(t, repo, "real", "torben@worldiety.de", now)

			s.runOnce(context.Background())

			for _, o := range []Outgoing{local, example, mixed} {
				got := option.Must(repo.FindByID(o.ID)).Unwrap()
				if got.Status != StatusFailed || got.Attempted() != 0 || !strings.HasPrefix(got.LastError, "test address: ") {
					t.Fatalf("%s: expected a failure without attempt, got %s after %d attempts: %s", o.Subject, got.Status, got.Attempted(), got.LastError)
				}
			}

			if got := option.Must(repo.FindByID(real.ID)).Unwrap(); got.Status == StatusFailed {
				t.Fatalf("the mail to a real address must not fail: %s", got.LastError)
			}

			if len(tc.servers) == 0 {
				if got := log.subjects(); len(got) != 1 || got[0] != "real" {
					t.Fatalf("expected only the mail to the real address to be sent, got %v", got)
				}
			}

			var mutex sync.Mutex
			if err := NewRetryOutgoing(&mutex, repo)(user.SU(), example.ID); err != nil {
				t.Fatal(err)
			}

			s.runOnce(context.Background())
			if got := option.Must(repo.FindByID(example.ID)).Unwrap(); got.Status != StatusFailed || got.Attempted() != 0 {
				t.Fatalf("a retried mail to a test address must fail again, got %s after %d attempts", got.Status, got.Attempted())
			}
		})
	}
}
