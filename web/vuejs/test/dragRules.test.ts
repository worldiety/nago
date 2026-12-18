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
	type DropArea,
	dropTarget,
	type ElementLike,
	keepsPointer,
	scrollSpeed,
} from '../src/components/shared/drag/dragRules.ts';

/** FakeElement mimics just enough of the DOM: whether it needs the pointer itself and a parent. */
class FakeElement implements ElementLike {
	readonly own: boolean;
	readonly parent: FakeElement | null;

	constructor(own: boolean, parent: FakeElement | null = null) {
		this.own = own;
		this.parent = parent;
	}

	closest(): FakeElement | null {
		for (let e: FakeElement | null = this; e; e = e.parent) {
			if (e.own) return e;
		}
		return null;
	}

	contains(other: ElementLike | null): boolean {
		for (let e = other as FakeElement | null; e; e = e.parent) {
			if (e === this) return true;
		}
		return false;
	}
}

describe('keepsPointer', () => {
	test('a text field within the area selects its text and does not drag', () => {
		const area = new FakeElement(false);
		const field = new FakeElement(true, area);
		assert.equal(keepsPointer(field, area), true);
		assert.equal(keepsPointer(new FakeElement(false, field), area), true);
	});

	test('any other content of the area drags', () => {
		const area = new FakeElement(false);
		assert.equal(keepsPointer(new FakeElement(false, area), area), false);
		assert.equal(keepsPointer(area, area), false);
		assert.equal(keepsPointer(null, area), false);
	});

	test('a view around the area, which keeps the pointer, does not affect the area', () => {
		const sheet = new FakeElement(true);
		const area = new FakeElement(false, sheet);
		assert.equal(keepsPointer(new FakeElement(false, area), area), false);
	});
});

describe('dropTarget', () => {
	const drop = (id: string, accepts?: string[]): DropArea => ({ id, canDrag: false, canDrop: true, accepts });
	const item = (id: string, canDrop = false): DropArea => ({ id, canDrag: true, canDrop });

	test('without any area, which takes a drop, there is no target', () => {
		assert.equal(dropTarget([], 'a'), null);
		assert.equal(dropTarget([item('b')], 'a'), null);
	});

	test('a folder within a column gets the drop, not the column', () => {
		const folder = drop('folder');
		assert.deepEqual(dropTarget([folder, drop('column')], 'a'), { area: folder, allowed: true });
	});

	test('what the folder does not take, goes to the column', () => {
		const column = drop('column', ['a']);
		assert.deepEqual(dropTarget([drop('folder', ['b']), column], 'a'), { area: column, allowed: true });
	});

	test('the innermost area refuses, if none accepts the id', () => {
		const folder = drop('folder', ['b']);
		assert.deepEqual(dropTarget([folder, drop('column', ['c'])], 'a'), { area: folder, allowed: false });
	});

	test('an entry between the pointer and the column does not hide the column', () => {
		const column = drop('column');
		assert.deepEqual(dropTarget([item('b'), column], 'a'), { area: column, allowed: true });
	});

	test('the dragged area and everything within it is no target, but the areas around it are', () => {
		const column = drop('column');
		assert.equal(dropTarget([drop('within'), item('a', true)], 'a'), null);
		assert.deepEqual(dropTarget([drop('within'), item('a', true), column], 'a'), { area: column, allowed: true });
	});

	test('an entry, which takes drops itself, gets another one, e.g. to swap both', () => {
		const other = item('b', true);
		assert.deepEqual(dropTarget([other], 'a'), { area: other, allowed: true });
	});
});

describe('scrollSpeed', () => {
	test('is zero away from the edges', () => {
		assert.equal(scrollSpeed(300, 0, 600), 0);
		assert.equal(scrollSpeed(60, 0, 600), 0);
		assert.equal(scrollSpeed(540, 0, 600), 0);
	});

	test('grows towards both edges', () => {
		assert.ok(scrollSpeed(40, 0, 600) < 0);
		assert.ok(scrollSpeed(10, 0, 600) < scrollSpeed(40, 0, 600));
		assert.ok(scrollSpeed(560, 0, 600) > 0);
		assert.ok(scrollSpeed(590, 0, 600) > scrollSpeed(560, 0, 600));
	});

	test('has a limit, also for a pointer, which has left the scroller', () => {
		assert.equal(scrollSpeed(600, 0, 600), scrollSpeed(650, 0, 600));
		assert.equal(scrollSpeed(0, 0, 600), scrollSpeed(-50, 0, 600));
	});

	test('a pointer far away does not scroll', () => {
		assert.equal(scrollSpeed(700, 0, 600), 0);
		assert.equal(scrollSpeed(-100, 0, 600), 0);
	});

	test('a small scroller keeps a zone, where nothing scrolls', () => {
		assert.equal(scrollSpeed(30, 0, 60), 0);
		assert.equal(scrollSpeed(0, 0, 0), 0);
	});
});
