// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package dropdown_test

import (
	"slices"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui/dropdown"
)

// renderedOptions renders the dropdown and returns the values and labels of its options in their order.
func renderedOptions(t *testing.T, d dropdown.TDropdown[string]) []string {
	t.Helper()
	app := nagotest.New(t, func(cfg *application.Configurator) {
		cfg.SetApplicationID("de.worldiety.nago.ui.dropdown.append")
		cfg.RootView("page", func(wnd core.Window) core.View { return d })
	})
	w := app.Open(t, nil, "page")
	var res []string
	for _, o := range w.Find(nagotest.Type[*proto.Select]()).Node().Component.(*proto.Select).Options {
		s := string(o.Value) + "=" + string(o.Label)
		if o.Disabled {
			s += "!"
		}
		res = append(res, s)
	}
	return res
}

func opt(v string) dropdown.Option[string] {
	return dropdown.Option[string]{Value: v, Label: "L" + v}
}

// TestDropdownAppend appends options in a loop and to the same dropdown twice: the options keep their order, neither
// value sees the options of the other one, and the slice of the caller stays as it is.
func TestDropdownAppend(t *testing.T) {
	given := make([]dropdown.Option[string], 1, 8)
	given[0] = opt("a")
	base := dropdown.Dropdown("Wahl", given, "a")

	loop := dropdown.Dropdown[string]("Wahl", nil, "")
	for _, v := range []string{"1", "2", "3"} {
		loop = loop.Append(opt(v))
	}

	ab := base.Append(opt("b"))
	ac := base.Append(opt("c"))
	abd := ab.Append(opt("d"), dropdown.Option[string]{Value: "e", Label: "Le", Disabled: true})
	replaced := abd.Options([]dropdown.Option[string]{opt("x")}).Append(opt("y"))

	for _, r := range []struct {
		name string
		d    dropdown.TDropdown[string]
		want []string
	}{
		{"base", base, []string{"a=La"}},
		{"loop", loop, []string{"1=L1", "2=L2", "3=L3"}},
		{"ab", ab, []string{"a=La", "b=Lb"}},
		{"ac", ac, []string{"a=La", "c=Lc"}},
		{"abd", abd, []string{"a=La", "b=Lb", "d=Ld", "e=Le!"}},
		{"nothing appended", ab.Append(), []string{"a=La", "b=Lb"}},
		{"Options replaces", replaced, []string{"x=Lx", "y=Ly"}},
	} {
		t.Run(r.name, func(t *testing.T) {
			if got := renderedOptions(t, r.d); !slices.Equal(got, r.want) {
				t.Errorf("options %v, want %v", got, r.want)
			}
		})
	}

	if len(given) != 1 || given[:2][1].Value != "" {
		t.Errorf("the slice of the caller changed: %v", given[:2])
	}
}
