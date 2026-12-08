/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

// The date picker edits a date in three number inputs (day, month, year). A person, who types a whole date like
// 01.01.2027 at once, expects the focus to move from part to part. Without that, every key lands in the day input,
// which a number input then holds as an invalid value, and leaving it silently restores the previous date.

export type DatePart = 'day' | 'month' | 'year';

export interface TypedDate {
	day: number;
	month: number;
	year: number;
}

const separators = new Set(['.', ',', '/', '-', ' ']);

// isDateSeparator tells whether key separates the parts of a date, as in 01.01.2027, 1/1/2027 or 01-01-2027.
export function isDateSeparator(key: string): boolean {
	return separators.has(key);
}

// isPartComplete tells whether the typed value of part leaves nothing more to type, so that the focus moves on: a day
// or month with two digits, or with one digit, which cannot start a valid two-digit value (day 4 to 9, month 2 to 9).
// A year is never complete this way, because it may have any number of digits.
export function isPartComplete(part: DatePart, value: string): boolean {
	if (part === 'year') {
		return false;
	}

	const digits = value.replace(/\D/g, '');
	if (digits.length >= 2) {
		return true;
	}

	if (digits.length === 1) {
		const digit = Number(digits);
		return part === 'day' ? digit > 3 : digit > 1;
	}

	return false;
}

// parseTypedDate reads a whole date with a four-digit year, as it is pasted into a part, like 01.01.2027, 1.1.2027 or
// 1/1/2027, and returns undefined for anything else, also for a day, which the month does not have.
export function parseTypedDate(text: string): TypedDate | undefined {
	const match = /^\s*(\d{1,2})[.,/\- ](\d{1,2})[.,/\- ](\d{4})\s*$/.exec(text);
	if (!match) {
		return undefined;
	}

	const day = Number(match[1]);
	const month = Number(match[2]);
	const year = Number(match[3]);
	if (month < 1 || month > 12) {
		return undefined;
	}

	const daysOfMonth = new Date(year, month, 0).getDate();
	if (day < 1 || day > daysOfMonth) {
		return undefined;
	}

	return { day, month, year };
}

// clampMonth limits a month, which may be 0 or above 12 after typing, to 1 to 12.
export function clampMonth(month: number): number {
	return Math.min(12, Math.max(1, month));
}

// clampDay limits a day, which may be 0 or beyond the month after typing, to the days of month in year.
export function clampDay(day: number, month: number, year: number): number {
	const daysOfMonth = new Date(year, month, 0).getDate();
	return Math.min(daysOfMonth, Math.max(1, day));
}

// PartAdvance decides whether a typed separator moves the focus to the next part. When the digits of a part already
// moved the focus on, the separator, which follows them, belongs to that part and must not move the focus once more:
// in 01.01.2027 the "01" completes the day and the "." after it must not skip the month.
export class PartAdvance {
	private advancedByDigits = false;

	// advancedAfterDigits records that the digits of a part moved the focus on.
	advancedAfterDigits(): void {
		this.advancedByDigits = true;
	}

	// typed tells, for one typed character, whether it moves the focus to the next part; every character other than a
	// separator ends the waiting for a separator.
	typed(char: string): boolean {
		if (!isDateSeparator(char)) {
			this.advancedByDigits = false;
			return false;
		}

		const moves = !this.advancedByDigits;
		this.advancedByDigits = false;
		return moves;
	}

	// edited ends the waiting for a separator after any change other than typing, like deleting.
	edited(): void {
		this.advancedByDigits = false;
	}
}
