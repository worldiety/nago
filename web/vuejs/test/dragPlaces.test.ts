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
	type Area,
	besideAbove,
	type Box,
	intoAt,
	makeSpace,
	nearest,
	placeAt,
	type Space,
} from '../src/components/dragdrop/dragPlaces.ts';

const none = new Set<string>();

/** column stacks entries of the given heights with a gap. */
function column(id: string, heights: Record<string, number>, gap = 10): Area {
	let top = 0;
	const boxes = Object.entries(heights).map(([box, height]) => {
		const b = { id: box, start: 0, top, width: 100, height };
		top += height + gap;
		return b;
	});
	return { id, layout: 'column', boxes, gap, width: 100, rtl: false };
}

/** row puts entries of the given widths side by side. */
function row(id: string, widths: Record<string, number>, rtl = false): Area {
	let start = 0;
	const boxes = Object.entries(widths).map(([box, width]) => {
		const b = { id: box, start, top: 0, width, height: 50 };
		start += width + 10;
		return b;
	});
	return { id, layout: 'row', boxes, gap: 10, width: 500, rtl };
}

/** grid has columns of 100 with a gap of 10. The natural height of each entry is 50 or the given one. */
function grid(id: string, entries: string, columns: number, heights: Record<string, number> = {}): Area {
	const natural = [...entries].map((e) => heights[e] ?? 50);
	const boxes: Box[] = [];
	let top = 0;
	for (let i = 0; i < entries.length; i += columns) {
		const height = Math.max(...natural.slice(i, i + columns));
		for (let c = i; c < Math.min(i + columns, entries.length); c++)
			boxes.push({ id: entries[c], start: (c - i) * 110, top, width: 100, height, natural: natural[c] });
		top += height + 10;
	}
	return { id, layout: { columns, width: 100 }, boxes, gap: 10, width: columns * 110 - 10, rtl: false };
}

/** wrap puts entries of the given widths side by side, as long as the width is sufficient. */
function wrap(id: string, widths: Record<string, number>, width: number): Area {
	let start = 0;
	let top = 0;
	const boxes = Object.entries(widths).map(([box, w]) => {
		if (start > 0 && start + w > width) {
			start = 0;
			top += 30;
		}
		const b = { id: box, start, top, width: w, height: 20 };
		start += w + 10;
		return b;
	});
	return { id, layout: 'wrap', boxes, gap: 10, width, rtl: false };
}

/** layout returns, what the user sees during the drag: each entry and the slot (_) row by row, separated by /. */
function layout(area: Area, dragged: string, space: Space | null): string {
	const boxes = area.boxes
		.filter((b) => b.id !== dragged)
		.map((b) => {
			const shift = space!.shifts.get(b.id) ?? { x: 0, y: 0 };
			return { ...b, start: b.start + (area.rtl ? -shift.x : shift.x), top: b.top + shift.y };
		});
	if (space!.slot.list === area.id) boxes.push({ ...space!.slot, id: '_' });
	boxes.sort((a, b) => a.top - b.top || a.start - b.start);

	let text = '';
	boxes.forEach((b, i) => {
		const last = boxes[i - 1];
		const below = last && b.top !== last.top;
		if (last && area.layout === 'column') assert.equal(b.top, last.top + last.height + area.gap, `above ${b.id}`);
		else if (last && !below) assert.equal(b.start, last.start + last.width + area.gap, `beside ${b.id}`);
		else assert.equal(b.start, 0, `the row of ${b.id} begins at the start`);
		text += (below && area.layout !== 'column' ? '/' : '') + b.id;
	});
	return text;
}

describe('placeAt in a column', () => {
	// a 0-20, b 30-70, c 80-100
	const area = column('l', { a: 20, b: 40, c: 20 });
	const at = (dragged: string, y: number, a = area) => placeAt(a, dragged, none, 50, y);

	test('an entry gives way behind its middle', () => {
		assert.equal(at('x', 9), 'a');
		assert.equal(at('x', 10), 'b');
		assert.equal(at('x', 49), 'b');
		assert.equal(at('x', 50), 'c');
		assert.equal(at('x', 90), '');
	});

	test('each height has a place, also beyond the list, in a gap and without any entry', () => {
		assert.equal(at('x', -1000), 'a');
		assert.equal(at('x', 25), 'b');
		assert.equal(at('x', 1000), '');
		assert.equal(at('x', 5, column('l', {})), '');
	});

	test('the dragged entry is no neighbour', () => {
		assert.equal(at('b', 35), 'c');
		assert.equal(at('c', 95), '');
	});
});

describe('placeAt in a row', () => {
	test('an entry gives way behind its middle', () => {
		const area = row('l', { a: 20, b: 40, c: 20 });
		assert.equal(placeAt(area, 'a', none, 49, 0), 'b');
		assert.equal(placeAt(area, 'a', none, 51, 0), 'c');
		assert.equal(placeAt(area, 'a', none, 400, 900), '');
	});
});

describe('placeAt in a grid', () => {
	// a b c / d e f / g h
	const area = grid('l', 'abcdefgh', 3);
	/** result returns the order after the drop at the middle of an entry or beside it. */
	const result = (dragged: string, x: number, y: number) => {
		const before = placeAt(area, dragged, none, x, y);
		const rest = 'abcdefgh'.replace(dragged, '');
		return before ? rest.replace(before, dragged + before) : rest + dragged;
	};

	test('the dragged entry takes the place of the one below the pointer', () => {
		for (const dragged of 'abcdefgh') {
			area.boxes.forEach((b, i) => {
				for (const x of [b.start + 1, b.start + 99])
					assert.equal(result(dragged, x, b.top + 25).indexOf(dragged), i, `${dragged} to ${b.id}`);
			});
		}
	});

	test('each point has a place', () => {
		assert.equal(result('a', 270, 140), 'bcdefgha', 'behind the last one');
		assert.equal(result('a', 50, 900), 'bcdefgha', 'below all');
		assert.equal(result('h', -50, -50), 'habcdefg');
		assert.equal(result('h', 900, 10), 'abchdefg', 'beside the first row');
		assert.equal(result('a', 105, 54), 'bacdefgh', 'in a gap, the closer one counts');
	});

	test('an entry of another list goes before or behind the one below the pointer', () => {
		const at = (x: number, y: number) => placeAt(area, 'x', none, x, y);
		assert.equal(at(110 + 49, 25), 'b');
		assert.equal(at(110 + 51, 25), 'c');
		assert.equal(at(330, 25), 'd', 'behind the end of a row');
		assert.equal(at(110 + 51, 130), '');
		assert.equal(placeAt(grid('l', '', 3), 'x', none, 5, 5), '');
	});

	test('an entry, which takes others, gives way behind its middle', () => {
		const at = (x: number) => placeAt(area, 'a', new Set(['b']), x, 25);
		assert.equal(at(110 + 5), 'b');
		assert.equal(at(110 + 95), 'c');
	});
});

describe('makeSpace in a column', () => {
	const home = column('home', { a: 20, b: 40, c: 30, d: 20 });

	for (const [before, want] of [
		['a', '_acd'],
		['c', 'a_cd'],
		['d', 'ac_d'],
		['', 'acd_'],
	]) {
		test(`within a list before ${before || 'the end'}`, () => {
			const space = makeSpace(home, 'b', { to: home, before });
			assert.equal(layout(home, 'b', space), want);
			assert.deepEqual(space!.extra, { width: 0, height: 0 });
			assert.equal(space!.slot.height, 40);
		});
	}

	test('nothing is shifted at the own place', () => {
		const space = makeSpace(home, 'b', { to: home, before: 'c' });
		assert.equal(space!.shifts.size, 0);
		assert.equal(space!.slot.top, home.boxes[1].top);
	});

	for (const [before, want] of [
		['x', '_xy'],
		['y', 'x_y'],
		['', 'xy_'],
	]) {
		test(`in another list before ${before || 'the end'}`, () => {
			const to = { ...column('to', { x: 25, y: 35 }, 4), width: 80 };
			const space = makeSpace(home, 'b', { to, before });
			assert.equal(layout(to, 'b', space), want);
			assert.equal(layout(home, 'b', space), 'acd', 'the list, which it leaves, closes the gap');
			assert.deepEqual(space!.extra, { width: 0, height: 44 });
			assert.equal(space!.slot.width, 80, 'the free place has the width of the list');
		});
	}

	test('in a list within an entry, the outer one keeps its gap, so that the inner one stays below the pointer', () => {
		const to = column('to', { x: 25, y: 35 }, 4);
		const space = makeSpace(home, 'b', { to, before: 'y', inside: true });
		assert.equal(layout(to, 'b', space), 'x_y');
		assert.deepEqual([...space!.shifts.keys()], ['y']);
	});

	test('in an empty list', () => {
		const space = makeSpace(home, 'b', { to: column('to', {}), before: '' });
		assert.deepEqual(space!.slot, { list: 'to', rtl: false, start: 0, top: 0, width: 100, height: 40 });
		assert.equal(space!.extra.height, 40);
	});

	test('without a target, its own place stays free', () => {
		const space = makeSpace(home, 'b', null);
		assert.equal(space!.shifts.size, 0);
		assert.equal(layout(home, 'b', space), 'a_cd');
	});

	test('a neighbour, which has gone, means the end', () => {
		assert.equal(layout(home, 'b', makeSpace(home, 'b', { to: home, before: 'x' })), 'acd_');
	});

	test('the dragged entry has gone', () => assert.equal(makeSpace(home, 'x', null), null));
});

describe('makeSpace side by side', () => {
	test('in a row, also from right to left', () => {
		for (const rtl of [false, true]) {
			const area = row('l', { a: 20, b: 40, c: 30 }, rtl);
			const space = makeSpace(area, 'a', { to: area, before: 'c' });
			assert.equal(layout(area, 'a', space), 'b_c');
			assert.deepEqual(space!.shifts.get('b'), { x: rtl ? 30 : -30, y: 0 });
			assert.equal(space!.extra.width, 0);
		}
	});

	test('a row grows in its width and gives the entry its height', () => {
		const to = row('to', { x: 20, y: 40 });
		const space = makeSpace(column('home', { a: 30 }), 'a', { to, before: 'y' });
		assert.equal(layout(to, 'a', space), 'x_y');
		assert.deepEqual(space!.extra, { width: 110, height: 0 });
		assert.equal(space!.slot.height, 50);
	});

	test('in a grid, the entries move across its rows', () => {
		const area = grid('l', 'abcdefgh', 3);
		const at = (dragged: string, before: string) =>
			layout(area, dragged, makeSpace(area, dragged, { to: area, before }));
		assert.equal(at('a', 'f'), 'bcd/e_f/gh');
		assert.equal(at('h', 'b'), 'a_b/cde/fg');
		assert.equal(at('a', ''), 'bcd/efg/h_');
	});

	test('the rows of a grid are as high as their largest entry', () => {
		const area = grid('l', 'abcdef', 3, { b: 90 });
		const space = makeSpace(area, 'b', { to: area, before: 'f' });
		assert.equal(layout(area, 'b', space), 'acd/e_f');
		assert.deepEqual(space!.slot, { list: 'l', rtl: false, start: 110, top: 60, width: 100, height: 90 });
		assert.deepEqual(space!.extra, { width: 0, height: 0 });
		// so are the entries, which stay in a row or come into it
		assert.deepEqual(
			[...'acdef'].map((id) => space!.shifts.get(id)?.grows),
			[-40, -40, undefined, 40, 40]
		);
	});

	test('a grid grows by a row, if the last one is full', () => {
		const home = column('home', { x: 70 });
		const full = grid('to', 'abc', 3);
		assert.equal(makeSpace(home, 'x', { to: full, before: 'a' })!.extra.height, 80);
		assert.equal(layout(full, 'x', makeSpace(home, 'x', { to: full, before: 'b' })), 'a_b/c');
		assert.equal(makeSpace(home, 'x', { to: grid('to', 'ab', 3), before: 'a' })!.extra.height, 20);
	});

	test('a list, which wraps, fills its rows anew', () => {
		// a b / c d
		const area = wrap('l', { a: 30, b: 60, c: 50, d: 40 }, 110);
		assert.equal(layout(area, 'a', makeSpace(area, 'a', { to: area, before: '' })), 'b/cd/_');
		assert.equal(layout(area, 'a', makeSpace(area, 'a', { to: area, before: 'c' })), 'b_/cd');
		assert.equal(makeSpace(area, 'a', { to: area, before: '' })!.extra.height, 30);
	});
});

describe('intoAt', () => {
	const ids = new Set(['b']);

	test('the middle of an entry in a column', () => {
		const area = column('l', { a: 40, b: 40, c: 40 });
		assert.equal(intoAt(area, ids, undefined, 50, 59), '', 'above, it goes before');
		assert.equal(intoAt(area, ids, undefined, 50, 61), 'b');
		assert.equal(intoAt(area, ids, undefined, 50, 79), 'b');
		assert.equal(intoAt(area, ids, undefined, 50, 81), '', 'below, it goes behind');
		assert.equal(intoAt(area, ids, undefined, 50, 20), '', 'an entry, which takes none');
	});

	test('only the row above the list with its content', () => {
		const area = column('l', { a: 40, b: 200 });
		const boxes = area.boxes.map((b) => (b.id === 'b' ? { ...b, row: 40 } : b));
		assert.equal(intoAt({ ...area, boxes }, ids, undefined, 50, 89), 'b');
		assert.equal(intoAt({ ...area, boxes }, ids, undefined, 50, 91), '');
	});

	test('side by side, its left and right edges belong to the list', () => {
		const area = grid('l', 'abc', 3);
		assert.equal(intoAt(area, ids, undefined, 125, 1), '');
		assert.equal(intoAt(area, ids, undefined, 127, 1), 'b');
		assert.equal(intoAt(area, ids, undefined, 193, 49), 'b');
		assert.equal(intoAt(area, ids, undefined, 195, 49), '');
	});

	test('it counts, where the entry is shown', () => {
		for (const rtl of [false, true]) {
			const area = { ...grid('l', 'abcd', 3), rtl };
			const { shifts } = makeSpace(area, 'a', { to: area, before: '' })!;
			assert.equal(intoAt(area, ids, shifts, 50, 25), 'b');
			assert.equal(intoAt(area, ids, shifts, 160, 25), '');
		}
		// beside a large entry, it is as high as that
		const area = grid('l', 'abcd', 2, { a: 90 });
		const { shifts } = makeSpace(area, 'a', { to: area, before: '' })!;
		assert.equal(intoAt(area, ids, undefined, 160, 80), 'b');
		assert.equal(intoAt(area, ids, shifts, 50, 40), 'b');
		assert.equal(intoAt(area, ids, shifts, 50, 80), '');
	});
});

describe('besideAbove', () => {
	const { boxes } = grid('l', 'abcdefgh', 3);
	const of = (id: string, above: boolean) => boxes[besideAbove(boxes, 'abcdefgh'.indexOf(id), above)]?.id;

	test('the closest one in the next row', () => {
		assert.equal(of('e', true), 'b');
		assert.equal(of('e', false), 'h');
		assert.equal(of('f', false), 'h', 'the last row is shorter');
	});

	test('beyond the first and the last row', () => {
		assert.equal(of('b', true), undefined);
		assert.equal(of('g', false), undefined);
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
