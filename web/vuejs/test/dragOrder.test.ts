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
	accepts,
	beforeAt,
	type Entry,
	find,
	type List,
	type Order,
	orderOf,
	stays,
	takes,
} from '../src/components/dragdrop/dragOrder.ts';

function entry(id: string, kind = ''): Entry {
	return { id, kind, fixed: false, into: false };
}

function list(id: string, entries: string, accepts?: string[]): List<Entry> {
	return { id, entries: [...entries].map((e) => entry(e)), accepts };
}

function text(order: Order<Entry>): string {
	return [...order].map(([id, entries]) => `${id}:${entries.map((e) => e.id).join('')}`).join(' ');
}

describe('orderOf', () => {
	const lists = [list('one', 'abc'), list('two', 'de'), list('empty', '')];

	test('without a move, it is the order of the server', () => {
		assert.equal(text(orderOf(lists, [])), 'one:abc two:de empty:');
	});

	test('within a list, into another one and into an empty one', () => {
		assert.equal(text(orderOf(lists, [{ item: 'a', to: 'one', before: 'c' }])), 'one:bac two:de empty:');
		assert.equal(text(orderOf(lists, [{ item: 'a', to: 'one', before: '' }])), 'one:bca two:de empty:');
		assert.equal(text(orderOf(lists, [{ item: 'b', to: 'two', before: 'd' }])), 'one:ac two:bde empty:');
		assert.equal(text(orderOf(lists, [{ item: 'b', to: 'empty', before: '' }])), 'one:ac two:de empty:b');
	});

	test('several moves build on each other', () => {
		const moves = [
			{ item: 'a', to: 'two', before: 'e' },
			{ item: 'a', to: 'empty', before: '' },
			{ item: 'b', to: 'empty', before: 'a' },
		];
		assert.equal(text(orderOf(lists, moves)), 'one:c two:de empty:ba');
	});

	test('a move, which does not fit any more', () => {
		assert.equal(text(orderOf(lists, [{ item: 'x', to: 'one', before: '' }])), 'one:abc two:de empty:');
		assert.equal(text(orderOf(lists, [{ item: 'a', to: 'x', before: '' }])), 'one:abc two:de empty:');
		assert.equal(text(orderOf(lists, [{ item: 'a', to: 'two', before: 'x' }])), 'one:bc two:dea empty:');
	});

	test('an entry, which went into a closed one, is in no list', () => {
		const folder = { ...entry('f'), into: true };
		const lists = [{ id: 'one', entries: [folder, entry('a'), entry('b')] }];
		const into = { item: 'a', to: 'f', before: '' };
		assert.equal(text(orderOf(lists, [into])), 'one:fb');
		assert.equal(text(orderOf(lists, [into, { item: 'a', to: 'one', before: '' }])), 'one:fb');
		assert.equal(text(orderOf(lists, [{ item: 'a', to: 'b', before: '' }])), 'one:fab', 'b takes none');
		assert.equal(text(orderOf([...lists, list('f', 'x')], [into])), 'one:fb f:xa', 'a list shows its content');
	});

	test('the lists of the server stay unchanged', () => {
		orderOf(lists, [{ item: 'a', to: 'two', before: '' }]);
		assert.equal(text(orderOf(lists, [])), 'one:abc two:de empty:');
	});
});

describe('find', () => {
	const order = orderOf([list('one', 'ab'), { id: 'two', entries: [entry(''), entry('c')] }], []);

	test('an entry with its place', () => {
		const { list, index } = find(order, 'c')!;
		assert.deepEqual([list, index], ['two', 1]);
	});

	test('an unknown one and one without an id', () => {
		assert.equal(find(order, 'x'), null);
		assert.equal(find(order, ''), null);
	});
});

describe('accepts', () => {
	const from = { id: 'from', entries: [entry('a', 'ok'), entry('b', 'new')] };
	const order = orderOf([from], []);
	const ok = find(order, 'a')!;
	const other = find(order, 'b')!;

	test('any entry without a restriction', () => assert.ok(accepts(list('to', ''), other)));

	test('only its kinds', () => {
		assert.ok(accepts(list('to', '', ['ok']), ok));
		assert.ok(!accepts(list('to', '', ['ok']), other));
		assert.ok(!accepts(list('to', '', []), ok));
	});

	test('its own entries always', () => assert.ok(accepts({ ...from, accepts: [] }, other)));
});

describe('takes', () => {
	const folder = { ...entry('f', 'ok'), into: true };
	const order = orderOf([{ id: 'one', entries: [folder, entry('a', 'ok'), entry('b')] }, list('f', 'x')], []);
	const of = (id: string) => find(order, id)!;

	test('only an entry, which takes others, and never itself', () => {
		assert.ok(takes(folder, of('a')));
		assert.ok(!takes(entry('y'), of('a')));
		assert.ok(!takes(folder, of('f')));
	});

	test('only its kinds, but always what is in there already', () => {
		const limited = { ...folder, accepts: ['ok'] };
		assert.ok(takes(limited, of('a')));
		assert.ok(!takes(limited, of('b')));
		assert.ok(takes(limited, of('x')));
	});
});

describe('stays', () => {
	const order = orderOf([list('one', 'abc')], []);

	test('at the own place', () => {
		assert.ok(stays(find(order, 'a')!, { to: 'one', before: 'b' }));
		assert.ok(stays(find(order, 'c')!, { to: 'one', before: '' }));
	});

	test('at another place', () => {
		assert.ok(!stays(find(order, 'a')!, { to: 'one', before: 'c' }));
		assert.ok(!stays(find(order, 'c')!, { to: 'two', before: '' }));
	});
});

describe('beforeAt', () => {
	const entries = [entry('a'), entry(''), entry('b'), entry('c')];

	test('the index does not count the entry itself', () => {
		assert.equal(beforeAt(entries, 'a', 0), 'b');
		assert.equal(beforeAt(entries, 'c', 0), 'a');
		assert.equal(beforeAt(entries, 'x', 3), 'c');
		assert.equal(beforeAt(entries, 'x', 4), '');
		assert.equal(beforeAt(entries, 'x', -1), 'a');
	});
});
