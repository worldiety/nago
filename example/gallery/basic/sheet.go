// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"fmt"
	"slices"
	"strconv"

	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/sheet"
)

type product struct {
	Name     string
	Category string
	Stock    int
	Price    float64
}

var categories = []string{"Hardware", "Software", "Service"}

func init() {
	app.Register("sheet", func(wnd core.Window) core.View {
		products := core.AutoState[[]product](wnd).Init(func() []product {
			list := make([]product, 10_000)
			for i := range list {
				list[i] = product{Name: fmt.Sprintf("Product %d", i+1), Category: categories[i%3], Stock: i % 40, Price: float64(i%97)*1.25 + 3}
			}
			return list
		})

		header := []string{"Product", "Category", "Stock", "Price", "Value"}
		valueStyle := sheet.Style{Bold: true, BackgroundColor: "#fff4e0"}
		cell := func(row, col int) sheet.Cell {
			if row == 0 {
				return sheet.Cell{Text: header[col], Style: sheet.Style{Bold: true}}
			}

			p := products.Get()[row-1]
			switch col {
			case 0:
				return sheet.Cell{Text: p.Name, Editor: sheet.EditorText}
			case 1:
				return sheet.Cell{Text: p.Category, Editor: sheet.EditorSelect, Options: categories}
			case 2:
				v := strconv.Itoa(p.Stock)
				return sheet.Cell{Text: v, Value: v, Type: sheet.ValueNumber, Editor: sheet.EditorNumber}
			case 3:
				return money(p.Price, sheet.Style{})
			default:
				return money(float64(p.Stock)*p.Price, valueStyle)
			}
		}

		return sheet.Sheet("products", len(products.Get())+1, len(header), cell).
			Frozen(1, 1).
			ColumnWidths(map[int]float64{0: 160, 1: 120}).
			OnEdit(func(e sheet.Edit) error {
				list := slices.Clone(products.Get())
				p := &list[e.Row-1]
				switch e.Col {
				case 0:
					p.Name = e.Value
				case 1:
					p.Category = e.Value
				case 2:
					n, err := strconv.Atoi(e.Value)
					if err != nil || n < 0 {
						return std.NewLocalizedError("Invalid stock", "Enter a whole number of 0 or more.")
					}
					p.Stock = n
				}
				products.Set(list)
				return nil
			}).
			Frame(Frame{Width: Full, Height: L320})
	})
}

// money returns a read-only cell with an amount, which is copied as a number.
func money(v float64, style sheet.Style) sheet.Cell {
	return sheet.Cell{
		Text:  fmt.Sprintf("%.2f €", v),
		Value: strconv.FormatFloat(v, 'f', 2, 64),
		Type:  sheet.ValueNumber,
		Style: style,
	}
}
