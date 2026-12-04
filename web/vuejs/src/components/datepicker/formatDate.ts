/**
 * Copyright (c) 2025 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

import DatepickerDay from '@/components/datepicker/datepickerDay';

/**
 * Formats a date for screen readers including its weekday, e.g. "Freitag, 4. Dezember 2026".
 */
export function formatDateWithWeekday(date: Date): string {
	return date.toLocaleDateString('default', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
}

export function formatDatepickerDayWithWeekday(day: DatepickerDay): string {
	return formatDateWithWeekday(new Date(day.year, day.monthIndex, day.dayOfMonth));
}
