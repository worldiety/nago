// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package decimal_test

import (
	"strings"
	"testing"

	"go.wdy.de/nago/pkg/gostrict/std/big"
	"go.wdy.de/nago/pkg/gostrict/std/decimal"
)

// Scale counts the decimal places, which the value needs, not the scale, which the Dec carries. The engines agree on
// it by the money example of the differential test.
func TestScale(t *testing.T) {
	for _, row := range []struct {
		in   string
		want int32
	}{
		{"12.34", 2},
		{"12.340", 2},
		{"12.30", 1},
		{"12.00", 0},
		{"1200", 0},
		{"0", 0},
		{"0.000", 0},
		{"-0.050", 2},
		{"-7.1", 1},
		{"0.001", 3},
		{"1." + strings.Repeat("0", 999) + "1", 1000},
	} {
		d, ok := decimal.Parse(row.in)
		if !ok {
			t.Fatalf("premise: %s does not parse", row.in)
		}
		if got := decimal.Scale(d); got != row.want {
			t.Errorf("Scale(%s) = %d, want %d", row.in, got, row.want)
		}
		// the check of wokoda before db.Amount: d fits into n places without rounding, if and only if Scale(d) <= n
		for n := int32(0); n <= 4; n++ {
			fits := decimal.Cmp(d, decimal.Round(d, n, decimal.Down)) == 0
			if fits != (decimal.Scale(d) <= n) {
				t.Errorf("%s into %d places: Round says %v, Scale %d", row.in, n, fits, decimal.Scale(d))
			}
		}
	}

	// a scale out of range is clamped, like by the other functions
	for _, row := range []struct {
		d    decimal.Dec
		want int32
	}{
		{decimal.Dec{M: big.FromInt32(1200), S: -3}, 0},
		{decimal.Dec{M: big.Pow10(1000), S: 5000}, 0},
		{decimal.Dec{M: big.Add(big.Pow10(1000), big.FromInt32(1)), S: 5000}, 1000},
	} {
		if got := decimal.Scale(row.d); got != row.want {
			t.Errorf("Scale(%s with S %d) = %d, want %d", big.String(row.d.M), row.d.S, got, row.want)
		}
	}
}
