/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

// Run with: npm test (node strips the types itself, no further dependencies)
import assert from 'node:assert/strict';
import { describe, test } from 'node:test';
import {
	type DatePart,
	PartAdvance,
	clampDay,
	clampMonth,
	isDateSeparator,
	isPartComplete,
	parseTypedDate,
} from '../src/components/datepicker/datepickerTyping.ts';

describe('isPartComplete', () => {
	// each row next to its counterpart: complete moves the focus on, incomplete keeps it
	const rows: Array<[DatePart, string, boolean]> = [
		['day', '01', true],
		['day', '0', false],
		['day', '4', true],
		['day', '3', false],
		['day', '31', true],
		['month', '2', true],
		['month', '1', false],
		['month', '12', true],
		['month', '', false],
		['year', '2027', false],
		['year', '20', false],
	];
	for (const [part, value, complete] of rows) {
		test(`${part} "${value}" is ${complete ? 'complete' : 'not complete'}`, () => {
			assert.equal(isPartComplete(part, value), complete);
		});
	}
});

describe('isDateSeparator', () => {
	const rows: Array<[string, boolean]> = [
		['.', true],
		[',', true],
		['/', true],
		['-', true],
		['0', false],
		['Tab', false],
		['Shift', false],
	];
	for (const [key, separator] of rows) {
		test(`"${key}" ${separator ? 'is' : 'is not'} a separator`, () => {
			assert.equal(isDateSeparator(key), separator);
		});
	}
});

describe('parseTypedDate', () => {
	const rows: Array<[string, { day: number; month: number; year: number } | undefined]> = [
		['01.01.2027', { day: 1, month: 1, year: 2027 }],
		['1.1.2027', { day: 1, month: 1, year: 2027 }],
		['1/1/2027', { day: 1, month: 1, year: 2027 }],
		[' 29.02.2028 ', { day: 29, month: 2, year: 2028 }],
		['29.02.2027', undefined],
		['31.04.2027', undefined],
		['01.13.2027', undefined],
		['00.01.2027', undefined],
		['01.01.27', undefined],
		['2027-01-01', undefined],
		['', undefined],
	];
	for (const [text, date] of rows) {
		test(`"${text}" reads as ${date ? JSON.stringify(date) : 'no date'}`, () => {
			assert.deepEqual(parseTypedDate(text), date);
		});
	}
});

describe('clampMonth and clampDay', () => {
	// a leading 0 stays while typing and is raised only when the input is left; each row next to its counterpart
	const months: Array<[number, number]> = [
		[0, 1],
		[1, 1],
		[12, 12],
		[13, 12],
	];
	for (const [month, clamped] of months) {
		test(`month ${month} becomes ${clamped}`, () => {
			assert.equal(clampMonth(month), clamped);
		});
	}

	const days: Array<[number, number, number, number]> = [
		[0, 1, 2027, 1],
		[1, 1, 2027, 1],
		[31, 1, 2027, 31],
		[32, 1, 2027, 31],
		[29, 2, 2028, 29],
		[29, 2, 2027, 28],
		[31, 4, 2027, 30],
	];
	for (const [day, month, year, clamped] of days) {
		test(`day ${day} of ${month}/${year} becomes ${clamped}`, () => {
			assert.equal(clampDay(day, month, year), clamped);
		});
	}
});

describe('PartAdvance', () => {
	test('a separator after the digits completed a part is swallowed, a separator after an incomplete part moves', () => {
		const advance = new PartAdvance();
		// "01" completed the day, the "." after it belongs to the day
		advance.advancedAfterDigits();
		assert.equal(advance.typed('.'), false);
		// counterpart: "1" did not complete the month, so the "." moves to the year
		assert.equal(advance.typed('1'), false);
		assert.equal(advance.typed('.'), true);
	});

	test('an edit like deleting ends the waiting, so that a later separator moves again', () => {
		const advance = new PartAdvance();
		advance.advancedAfterDigits();
		advance.edited();
		assert.equal(advance.typed('/'), true);
		// counterpart: without the edit, the same separator is swallowed
		advance.advancedAfterDigits();
		assert.equal(advance.typed('/'), false);
	});
});
