// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

//go:build !gostrict

package ui

import nui "go.wdy.de/nago/presentation/ui"

func dragItemsOf(items []TDragItem) []nui.TDragItem {
	var res []nui.TDragItem
	for _, item := range items {
		res = append(res, get[nui.TDragItem](item.ref))
	}
	return res
}

func dragMoveOf(fn func(m DragMove) error) func(m nui.DragMove) error {
	if fn == nil {
		return nil
	}
	return func(m nui.DragMove) error { return fn(DragMove(m)) }
}
