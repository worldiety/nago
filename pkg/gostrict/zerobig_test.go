// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package gostrict_test

import (
	"testing"

	"go.wdy.de/nago/pkg/gostrict/internal/examples/money"
	"go.wdy.de/nago/pkg/gostrict/std/big"
	"go.wdy.de/nago/pkg/gostrict/std/decimal"
)

// TestZeroBig: the zero values of big.Int and decimal.Dec are 0, of a variable, of a field, which a literal leaves
// out, of the elements of list.Make, of opt.OrZero, of a missing element and of a named result. This test checks the
// values in Go, TestDifferential, that JavaScript, the host and the vm compute and return the same (wokoda, review of
// the ERP core, 2026-12-11).
func TestZeroBig(t *testing.T) {
	for _, row := range []struct{ in, parsed string }{{"x", "0"}, {"-2.50", "-2.50"}} {
		inc, half, field, sum, parsed, missing, n, d, line := money.Zeros(row.in)
		for name, got := range map[string][2]string{
			"var n big.Int; n + 1":                      {inc, "1"},
			"var d decimal.Dec; d + 0.5":                {half, "0.5"},
			"Line{Text: x}.Amount":                      {field, "0"},
			"sum of list.Make(3)":                       {sum, "0"},
			"opt.OrZero(decimal.Parse(" + row.in + "))": {parsed, row.parsed},
			"missing elements of a list and a map":      {missing, "0"},
			"the variable n as a result":                {big.String(n), "0"},
			"the named result":                          {decimal.String(d), "0"},
			"the field as a result":                     {decimal.String(line.Amount), "0"},
		} {
			if got[0] != got[1] {
				t.Errorf("%s: %q, want %q", name, got[0], got[1])
			}
		}
		if line.Text != "x" || decimal.Scale(d) != 0 || big.Sign(n) != 0 {
			t.Errorf("the results: %q, scale %d, sign %d", line.Text, decimal.Scale(d), big.Sign(n))
		}
	}
}
