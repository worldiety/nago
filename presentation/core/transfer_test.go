// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"go.wdy.de/nago/pkg/std"
)

// A refused file is no reason to look after the application, in contrast to an error, which nobody expected.
func TestLogLevelOfAFailedFile(t *testing.T) {
	for name, test := range map[string]struct {
		reason error
		level  string // empty if nothing is logged
	}{
		"localized": {fmt.Errorf("wrapped: %w", std.NewLocalizedError("Taken", "There is already such a file.")), "WARN"},
		"exists":    {os.ErrExist, "WARN"},
		"unknown":   {errors.New("disk is broken"), "ERROR"},
		"ended":     {ErrTransferEnded, ""},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureWarnings(t)
			sel := newSelection(t.Context(), "token", importEntry{importSource: &importSource{}})
			defer sel.cancel()

			file := &transfer{sel: sel, key: "1", state: transferWaiting}
			SelectedFile{transfer: file}.Reject(test.reason)

			if file.state != transferFailed || !errors.Is(file.err, test.reason) {
				t.Fatalf("unexpected state: %s %v", file.state, file.err)
			}

			if test.level == "" {
				if logs.Len() != 0 {
					t.Fatalf("unexpected log: %s", logs)
				}
				return
			}

			if n := strings.Count(logs.String(), "level="+test.level); n != 1 || strings.Count(logs.String(), "level=") != 1 {
				t.Fatalf("expected a single %s: %s", test.level, logs)
			}
		})
	}
}
