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
import { beforeEach, describe, mock, test } from 'node:test';
import { quietMillis, RenderingCatchUp } from '../src/shared/renderingCatchUp.ts';

describe('rendering catch up', () => {
	let rid: number;
	let requested: number[];
	let catchUp: RenderingCatchUp;

	beforeEach(() => {
		mock.timers.reset();
		mock.timers.enable({ apis: ['setTimeout'] });
		rid = 7;
		requested = [];
		catchUp = new RenderingCatchUp(
			() => rid,
			(id) => requested.push(id)
		);
	});

	test('requests a rendering, if a discarded one has been the last one', () => {
		catchUp.discarded();
		mock.timers.tick(quietMillis - 1);
		assert.deepEqual(requested, []);
		mock.timers.tick(1);
		assert.deepEqual(requested, [7]);
		mock.timers.tick(10 * quietMillis);
		assert.deepEqual(requested, [7], 'once is enough');
	});

	test('requests nothing, if a later rendering has arrived', () => {
		catchUp.discarded();
		mock.timers.tick(quietMillis / 2);
		catchUp.settled();
		mock.timers.tick(10 * quietMillis);
		assert.deepEqual(requested, []);
	});

	test('waits, while further renderings are discarded', () => {
		for (let i = 0; i < 10; i++) {
			catchUp.discarded();
			mock.timers.tick(quietMillis / 2);
		}
		assert.deepEqual(requested, []);
		mock.timers.tick(quietMillis);
		assert.deepEqual(requested, [7]);
	});

	test('waits, while the user goes on, and then requests with the last id', () => {
		catchUp.discarded();
		for (let i = 0; i < 10; i++) {
			mock.timers.tick(quietMillis - 1);
			rid++;
		}
		assert.deepEqual(requested, []);
		// the first one notices the last change, the second one the silence
		mock.timers.tick(quietMillis);
		assert.deepEqual(requested, []);
		mock.timers.tick(quietMillis);
		assert.deepEqual(requested, [17]);
	});

	test('requests again, if the answer has been discarded as well', () => {
		catchUp.discarded();
		mock.timers.tick(quietMillis);
		rid++;
		catchUp.discarded();
		mock.timers.tick(quietMillis);
		assert.deepEqual(requested, [7, 8]);
	});
});
