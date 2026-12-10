/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

// CLEARED_DATE is the value of a date state without a day, which the backend reads as the zero date, see the parsing
// of xtime.Date in core.State.
export const CLEARED_DATE = JSON.stringify({ d: 0, m: 0, y: 0 });

// isClearable reports, whether the date picker offers a button, which removes the selected date: only an optional
// field can be empty again, and only a selected date of an enabled field can be removed.
export function isClearable(
	optional: boolean | undefined,
	disabled: boolean | undefined,
	dateSelected: boolean
): boolean {
	return !!optional && !disabled && dateSelected;
}
