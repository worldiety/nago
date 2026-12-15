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
import { type Entry, explain, explicitID, match, type Target, trust } from '../src/shared/operateRefs.ts';

function button(name: string, context = '', id = ''): Target {
	return { role: 'button', name, context, id };
}

/** entry is the target within a snapshot, which had the given targets. */
function entry(t: Target, all: Target[] = [t]): Entry {
	const unique = all.filter((o) => o.role === t.role && o.name === t.name).length === 1;
	return { ...t, unique, trusted: false, warned: false };
}

describe('match', () => {
	const anna = button('Löschen', 'Anna Löschen');
	const ben = button('Löschen', 'Ben Löschen');
	const cem = button('Löschen', 'Cem Löschen');
	const list = [anna, ben, cem];

	test('takes the same element, if nothing has been rendered', () => {
		const same = button('Löschen', 'x');
		assert.deepEqual(match(entry(same, [same, same]), [same, same], 1, true), { kind: 'found', index: 1 });
	});

	test('follows the row, although vue has reused the element of the removed one', () => {
		// Anna has been removed, so the first button belongs to Ben now
		assert.deepEqual(match(entry(ben, list), [ben, cem], 1, false), { kind: 'found', index: 0 });
	});

	test('never hits the next row, if the own one is gone', () => {
		assert.deepEqual(match(entry(anna, list), [ben, cem], 0, false), { kind: 'gone' });
		// even if only one row is left
		assert.deepEqual(match(entry(anna, list), [cem], 0, false), { kind: 'gone' });
	});

	test('refuses rows, which look the same', () => {
		const twins = [anna, anna];
		assert.deepEqual(match(entry(anna, twins), twins, 0, false), { kind: 'ambiguous', count: 2 });
	});

	test('tells twins apart by the id of the application', () => {
		const first = button('Löschen', 'Anna Löschen', 'del-1');
		const second = button('Löschen', 'Anna Löschen', 'del-2');
		assert.deepEqual(match(entry(second, [first, second]), [second], 0, false), { kind: 'found', index: 0 });
		assert.deepEqual(match(entry(first, [first, second]), [second], 0, false), { kind: 'gone' });
	});

	test('uses the text around it, if an id is used twice', () => {
		const first = button('Löschen', 'Anna Löschen', 'del');
		const second = button('Löschen', 'Ben Löschen', 'del');
		assert.deepEqual(match(entry(second, [first, second]), [first, second], -1, false), {
			kind: 'found',
			index: 1,
		});
	});

	test('reports another name of the same id', () => {
		const start = button('Start', '', 'toggle');
		const stop = button('Stopp', '', 'toggle');
		assert.deepEqual(match(entry(start), [stop], 0, false), { kind: 'changed', before: 'Start', after: 'Stopp' });
	});

	test('reports a single button, which belongs to something else now', () => {
		// the details of another person are shown meanwhile
		const m = match(entry(anna), [cem], 0, false);
		assert.deepEqual(m, { kind: 'changed', before: 'Anna Löschen', after: 'Cem Löschen' });
		assert.match(explain(7, entry(anna), m), /ref=7.*Anna Löschen.*Cem Löschen/);
	});

	test('ignores the text of the whole page', () => {
		const before = button('Speichern', `Stand 1 ${'x'.repeat(400)}`);
		const after = button('Speichern', `Stand 2 ${'x'.repeat(400)}`);
		assert.deepEqual(match(entry(before), [after], 0, false), { kind: 'found', index: 0 });
	});

	test('accepts a counting text only after the agent knows about it', () => {
		const before = button('Aktualisieren', 'vor 3 Sekunden Aktualisieren');
		const after = button('Aktualisieren', 'vor 4 Sekunden Aktualisieren');
		assert.equal(match(entry(before), [after], 0, false).kind, 'changed');
		assert.equal(match({ ...entry(before), warned: true }, [after], 0, false).kind, 'found');
		// but still never another person
		assert.equal(match({ ...entry(anna), warned: true }, [cem], 0, false).kind, 'changed');
	});
});

describe('trust', () => {
	const none = () => -1;

	test('the own steps may change the text around a single button', () => {
		const before = button('+1', 'Zähler: 3 +1');
		const e = entry(before);
		trust([e], [before], none, false);
		assert.equal(match(e, [button('+1', 'Zähler: 4 +1')], -1, false).kind, 'found');
	});

	test('not, if it has changed before the first step', () => {
		const e = entry(button('Löschen', 'Anna Löschen'));
		const now = [button('Löschen', 'Cem Löschen')];
		trust([e], now, none, false);
		assert.equal(match(e, now, -1, false).kind, 'changed');
	});

	test('never within a list', () => {
		const list = [button('Löschen', 'Anna Löschen'), button('Löschen', 'Ben Löschen')];
		const e = entry(list[0], list);
		trust([e], list, none, false);
		assert.equal(match(e, [list[1]], 0, false).kind, 'gone');
	});
});

test('explicitID knows the ids of the components', () => {
	assert.equal(explicitID('save'), 'save');
	assert.equal(explicitID('ora_IDnXCiFviltH'), '');
	assert.equal(explicitID('headlessui-menu-item-v-0-13-2'), '');
	assert.equal(explicitID(''), '');
});
