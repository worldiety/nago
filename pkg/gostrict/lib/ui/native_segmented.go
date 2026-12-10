// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

//go:build !gostrict

package ui

import nui "go.wdy.de/nago/presentation/ui"

func segmentedOptionsOf(options []SegmentedOption) []nui.SegmentedOption {
	res := make([]nui.SegmentedOption, 0, len(options))
	for _, o := range options {
		res = append(res, nui.SegmentedOption{Value: o.Value, Label: o.Label, Disabled: o.Disabled})
	}
	return res
}
