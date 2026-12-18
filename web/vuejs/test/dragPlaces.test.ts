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
import { type Column, makeSpace, nearest, placeAt } from '../src/components/dragdrop/dragPlaces.ts';

/** column stacks entries of the given heights with a gap, beginning at the top, e.g. below a padding. */
function column(id: string, heights: Record<string, number>, gap = 10, top = 0): Column {
	let y = top;
	const boxes = Object.entries(heights).map(([box, height]) => {
		const b = { id: box, top: y, height };
		y += height + gap;
		return b;
	});
	return { id, boxes, gap, top };
}

/** layout returns, what the user sees during the drag: each entry and the slot (_) with its top, from top to bottom. */
function layout(col: Column, dragged: string, space: ReturnType<typeof makeSpace>): string {
	const rows = col.boxes
		.filter((b) => b.id !== dragged)
		.map((b) => ({ id: b.id, top: b.top + (space!.shifts.get(b.id) ?? 0), height: b.height }));
	if (space!.slot.list === col.id) rows.push({ id: '_', top: space!.slot.top, height: space!.slot.height });
	rows.sort((a, b) => a.top - b.top);
	rows.forEach((r, i) => {
		const next = rows[i + 1];
		if (next) assert.equal(next.top, r.top + r.height + col.gap, `no hole and no overlap behind ${r.id}`);
	});
	return rows.map((r) => r.id).join('');
}

describe('placeAt', () => {
	// a 0-20, b 30-70, c 80-100
	const { boxes } = column('l', { a: 20, b: 40, c: 20 });

	test('an entry gives way behind its middle', () => {
		assert.equal(placeAt(boxes, 'x', 9), 'a');
		assert.equal(placeAt(boxes, 'x', 10), 'b');
		assert.equal(placeAt(boxes, 'x', 49), 'b');
		assert.equal(placeAt(boxes, 'x', 50), 'c');
		assert.equal(placeAt(boxes, 'x', 90), '');
	});

	test('each height has a place, also beyond the list, in a gap and without any entry', () => {
		assert.equal(placeAt(boxes, 'x', -1000), 'a');
		assert.equal(placeAt(boxes, 'x', 25), 'b');
		assert.equal(placeAt(boxes, 'x', 1000), '');
		assert.equal(placeAt([], 'x', 5), '');
	});

	test('the dragged entry is no neighbour', () => {
		assert.equal(placeAt(boxes, 'b', 35), 'c');
		assert.equal(placeAt(boxes, 'c', 95), '');
	});
});

describe('makeSpace', () => {
	const home = column('home', { a: 20, b: 40, c: 30, d: 20 }, 10, 5);

	for (const [before, want] of [
		['a', '_acd'],
		['c', 'a_cd'],
		['d', 'ac_d'],
		['', 'acd_'],
	]) {
		test(`within a list before ${before || 'the end'}`, () => {
			const space = makeSpace(home, 'b', { to: home, before });
			assert.equal(layout(home, 'b', space), want);
			assert.equal(space!.extra, 0);
			assert.equal(space!.slot.height, 40);
		});
	}

	test('nothing is shifted at the own place', () => {
		const space = makeSpace(home, 'b', { to: home, before: 'c' });
		assert.equal(space!.shifts.size, 0);
		assert.equal(space!.slot.top, home.boxes[1].top);
	});

	test('the first entry begins at the top', () => {
		assert.equal(makeSpace(home, 'b', { to: home, before: 'a' })!.slot.top, 5);
	});

	for (const [before, want] of [
		['x', '_xy'],
		['y', 'x_y'],
		['', 'xy_'],
	]) {
		test(`in another list before ${before || 'the end'}`, () => {
			const to = column('to', { x: 25, y: 35 }, 4, 8);
			const space = makeSpace(home, 'b', { to, before });
			assert.equal(layout(to, 'b', space), want);
			assert.equal(layout(home, 'b', space), 'acd', 'the list, which it leaves, closes the gap');
			assert.equal(space!.extra, 44);
		});
	}

	test('in a list within an entry, the outer one keeps its gap, so that the inner one stays below the pointer', () => {
		const to = column('to', { x: 25, y: 35 }, 4, 8);
		const space = makeSpace(home, 'b', { to, before: 'y', inside: true });
		assert.equal(layout(to, 'b', space), 'x_y');
		assert.deepEqual([...space!.shifts.keys()], ['y']);
	});

	test('in an empty list', () => {
		const space = makeSpace(home, 'b', { to: column('to', {}, 10, 8), before: '' });
		assert.deepEqual(space!.slot, { list: 'to', top: 8, height: 40 });
		assert.equal(space!.extra, 40);
	});

	test('without a target, its own place stays free', () => {
		const space = makeSpace(home, 'b', null);
		assert.equal(space!.shifts.size, 0);
		assert.deepEqual(space!.slot, { list: 'home', top: home.boxes[1].top, height: 40 });
	});

	test('the dragged entry has gone', () => {
		assert.equal(makeSpace(home, 'x', null), null);
	});
});

describe('nearest', () => {
	const long = { id: 'long', rect: { left: 0, top: 100, right: 100, bottom: 600 } };
	const short = { id: 'short', rect: { left: 120, top: 100, right: 220, bottom: 140 } };
	const below = { id: 'below', rect: { left: 120, top: 400, right: 220, bottom: 440 } };
	const at = (x: number, y: number, lists = [long, short]) => nearest(lists, x, y)?.id;

	test('between two lists, the closer one counts', () => {
		assert.equal(at(105, 120), 'long');
		assert.equal(at(115, 120), 'short');
	});

	test('a short list reaches as far as the long one', () => {
		assert.equal(at(170, 590), 'short');
		assert.equal(at(170, 632), undefined, 'below all lists');
	});

	test('a little above and below all lists', () => {
		assert.equal(at(170, 70), 'short');
		assert.equal(at(50, 630), 'long');
		assert.equal(at(50, 633), undefined);
	});

	test('far beside', () => {
		assert.equal(at(252, 120), 'short');
		assert.equal(at(253, 120), undefined);
	});

	test('between two lists of a column', () => {
		assert.equal(at(170, 200, [long, short, below]), 'short');
		assert.equal(at(170, 300, [long, short, below]), 'below');
	});

	test('without a list', () => assert.equal(nearest([], 0, 0), null));
});
