// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"strconv"
	"testing"
)

// TestParseDuration checks the rules of DurationField row by row; each rejection stands next to the row, which
// passes and differs only in what the rule checks.
func TestParseDuration(t *testing.T) {
	rows := []struct {
		typed   string
		minutes int
		ok      bool
	}{
		// hours and minutes with ":"
		{"1:30", 90, true},
		{"01:30", 90, true},
		{"1:5", 65, true},
		{"1:", 60, true},
		{":45", 45, true},
		{"0:00", 0, true},
		{"25:00", 1500, true},
		{"9999:59", 9999*60 + 59, true},
		{"10000:00", 0, false},
		{"1:59", 119, true},
		{"1:60", 0, false},
		{"1:300", 0, false},
		{":", 0, false},
		{"1:3a", 0, false},
		{"-1:30", 0, false},
		{"1:30:00", 0, false},
		// decimal hours with "," or "."
		{"1,5", 90, true},
		{"1.5", 90, true},
		{"0,25", 15, true},
		{"1,33", 80, true}, // 79.8 minutes
		{"0,1", 6, true},
		{",5", 30, true},
		{"1,", 60, true},
		{"0,0083", 0, true},  // 0.498 minutes
		{"0,00834", 1, true}, // 0.5004 minutes, half up
		{"0,025", 2, true},   // exactly 1.5 minutes, half up
		{"0,999", 60, true},
		{"0,123456", 7, true},
		{"0,1234567", 0, false},
		{"9999,5", 9999*60 + 30, true},
		{"10000,5", 0, false},
		{",", 0, false},
		{"1,5,3", 0, false},
		{"1, 5", 0, false},
		{"-1,5", 0, false},
		// digits without a separator
		{"8", 480, true},
		{"0", 0, true},
		{"12", 720, true},
		{"99", 5940, true},
		{"130", 90, true},
		{"159", 119, true},
		{"190", 19 * 60, true}, // HH:M, the beginning of 1900
		{"083", 8*60 + 3, true},
		{"0130", 90, true},
		{"1000", 600, true},
		{"1959", 19*60 + 59, true},
		{"1960", 0, false},
		{"10000", 0, false},
		{"1 30", 0, false},
		// units
		{"90 min", 90, true},
		{"90min", 90, true},
		{"90 MIN", 90, true},
		{"90 mi", 90, true},
		{"90 m", 90, true},
		{"0 min", 0, true},
		{"130 min", 130, true},
		{"999999 min", 999999, true},
		{"1000000 min", 0, false},
		{"min", 0, false},
		{"1,5 min", 0, false},
		{"2h", 120, true},
		{"2 H", 120, true},
		{"130 h", 130 * 60, true}, // with the unit three digits are hours
		{"1,5 h", 90, true},
		{"1:30h", 90, true},
		{"10000 h", 0, false},
		{"h", 0, false},
		{"1:60 h", 0, false},
		// spaces at the edges, nothing at all
		{"  1:30  ", 90, true},
		{"", 0, false},
		{"   ", 0, false},
		{"abc", 0, false},
		{"1½", 0, false},
	}

	for _, r := range rows {
		t.Run(strconv.Quote(r.typed), func(t *testing.T) {
			minutes, ok := parseDuration(r.typed)
			if ok != r.ok || minutes != r.minutes {
				t.Errorf("parseDuration(%q) = %d, %v, want %d, %v", r.typed, minutes, ok, r.minutes, r.ok)
			}
		})
	}
}

// TestDurationFieldValueAndText checks the value of the state and the shown text for typed texts.
func TestDurationFieldValueAndText(t *testing.T) {
	rows := []struct {
		typed, value, text string
	}{
		{"1:30", "1:30", "1:30"},
		{"01:30", "1:30", "1:30"},
		{"0130", "1:30", "1:30"},
		{"1000", "10:00", "10:00"},
		{"130", "1:30", "130"},       // a fourth digit may follow
		{"1,5", "1:30", "1,5"},       // a further digit may follow
		{"1:3", "1:03", "1:3"},       // a second digit of the minutes may follow
		{"8", "8:00", "8"},           // may become 8:30
		{"90 min", "1:30", "90 min"}, // units stay as typed
		{"1:30h", "1:30", "1:30h"},
		{"0:05", "0:05", "0:05"},
		{"12:00", "12:00", "12:00"},
		{"  1:30 ", "1:30", "1:30"},
		{"", "", ""},
		{"  ", "", "  "},
		{"1:60", "1:60", "1:60"}, // no duration: the state holds the text as typed
		{"abc", "abc", "abc"},
	}

	for _, r := range rows {
		t.Run(strconv.Quote(r.typed), func(t *testing.T) {
			if v := durationFieldValue(r.typed); v != r.value {
				t.Errorf("durationFieldValue(%q) = %q, want %q", r.typed, v, r.value)
			}
			if s := durationFieldText(r.typed); s != r.text {
				t.Errorf("durationFieldText(%q) = %q, want %q", r.typed, s, r.text)
			}
		})
	}
}

// TestDurationFieldTypingShowsNoError types each duration of up to four digits digit by digit: every beginning of it
// is a duration, so the field shows no error on the way.
func TestDurationFieldTypingShowsNoError(t *testing.T) {
	for h := 0; h <= 99; h++ {
		for m := 0; m <= 59; m++ {
			s := strconv.Itoa(h/10) + strconv.Itoa(h%10) + strconv.Itoa(m/10) + strconv.Itoa(m%10)
			for i := 1; i <= len(s); i++ {
				if _, ok := parseDuration(s[:i]); !ok {
					t.Fatalf("typing %s: %q is no duration", s, s[:i])
				}
			}
			if got, _ := parseDuration(s); got != h*60+m {
				t.Fatalf("parseDuration(%q) = %d, want %d", s, got, h*60+m)
			}
		}
	}
}
