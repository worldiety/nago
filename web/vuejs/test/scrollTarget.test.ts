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
import { alignDelta, isWithin, nearestDelta } from '../src/components/scrollview/scrollTarget.ts';

// a bar of 375 px, which does not begin at the edge of the window
const bar = { start: 20, end: 395 };

describe('scroll target', () => {
	test('is aligned at the end or at the start of the container', () => {
		const behind = { start: 1114, end: 1270 };
		assert.equal(alignDelta(bar, behind, false), 875);
		assert.equal(alignDelta(bar, behind, true), 1094);

		const before = { start: -700, end: -544 };
		assert.equal(alignDelta(bar, before, false), -939);
		assert.equal(alignDelta(bar, before, true), -720);
	});

	test('needs no further scrolling, once it is aligned', () => {
		const target = { start: 1114, end: 1270 };
		for (const alignStart of [false, true]) {
			const delta = alignDelta(bar, target, alignStart);
			const scrolled = { start: target.start - delta, end: target.end - delta };
			assert.equal(alignDelta(bar, scrolled, alignStart), 0);
			assert.equal(isWithin(bar, scrolled), true);
		}
	});

	test('is visible only as a whole, apart from rounding', () => {
		assert.equal(isWithin(bar, { start: 20, end: 120 }), true);
		assert.equal(isWithin(bar, { start: 19.4, end: 120 }), true);
		assert.equal(isWithin(bar, { start: 295, end: 395.5 }), true);
		assert.equal(isWithin(bar, { start: 10, end: 120 }), false);
		assert.equal(isWithin(bar, { start: 300, end: 410 }), false);
		assert.equal(isWithin(bar, { start: 0, end: 500 }), false);
	});

	test('scrolls the shortest distance to the nearest edge', () => {
		assert.equal(nearestDelta(bar, { start: 100, end: 200 }), 0);
		assert.equal(nearestDelta(bar, { start: 350, end: 450 }), 55);
		assert.equal(nearestDelta(bar, { start: -30, end: 70 }), -50);
		// larger than the container: show its near edge, or stay within it
		assert.equal(nearestDelta(bar, { start: 100, end: 600 }), 80);
		assert.equal(nearestDelta(bar, { start: -300, end: 200 }), -195);
		assert.equal(nearestDelta(bar, { start: 0, end: 600 }), 0);
	});
});
