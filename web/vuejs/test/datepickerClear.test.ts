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
import { CLEARED_DATE, isClearable } from '../src/components/datepicker/datepickerClear.ts';

describe('CLEARED_DATE', () => {
	test('is the zero date, which the backend reads (TestSingleDatePickerClear sends the same text)', () => {
		assert.equal(CLEARED_DATE, '{"d":0,"m":0,"y":0}');
		assert.deepEqual(JSON.parse(CLEARED_DATE), { d: 0, m: 0, y: 0 });
	});
});

describe('isClearable', () => {
	// each row next to its counterpart, which differs in one condition
	const rows: Array<[boolean | undefined, boolean | undefined, boolean, boolean]> = [
		// optional, disabled, dateSelected, clearable
		[true, false, true, true],
		[true, undefined, true, true],
		[false, false, true, false],
		[undefined, false, true, false],
		[true, true, true, false],
		[true, false, false, false],
	];
	for (const [optional, disabled, dateSelected, clearable] of rows) {
		test(`optional=${optional} disabled=${disabled} selected=${dateSelected} is ${clearable ? '' : 'not '}clearable`, () => {
			assert.equal(isClearable(optional, disabled, dateSelected), clearable);
		});
	}
});
