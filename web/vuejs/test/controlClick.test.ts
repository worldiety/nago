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
import { handleControlClick, keepUnboundValue } from '../src/components/shared/controlClick.ts';

/** click passes a click through the input, its wrapper and the clickable stack around it, like the browser does. */
function click(ui: { inputValue?: number; disabled?: boolean }) {
	let stopped = false;
	const seen = { updates: 0, stackActions: 0, toggledByBrowser: true };
	const event = {
		stopPropagation: () => (stopped = true),
		preventDefault: () => (seen.toggledByBrowser = false),
	};

	keepUnboundValue(ui, event);
	if (!stopped) handleControlClick(ui, event, () => seen.updates++);
	if (!stopped) seen.stackActions++;
	return seen;
}

describe('a click on a radio button or checkbox within a clickable stack', () => {
	const cases = [
		{
			name: 'with a bound state, only the state is updated',
			ui: { inputValue: 7 },
			want: { updates: 1, stackActions: 0, toggledByBrowser: true },
		},
		{
			name: 'without a bound state, the action of the stack runs and the browser does not toggle the control',
			ui: {},
			want: { updates: 0, stackActions: 1, toggledByBrowser: false },
		},
		{
			name: 'a pointer of 0 is no bound state',
			ui: { inputValue: 0 },
			want: { updates: 0, stackActions: 1, toggledByBrowser: false },
		},
		{
			name: 'disabled with a bound state, nothing is updated',
			ui: { inputValue: 7, disabled: true },
			want: { updates: 0, stackActions: 1, toggledByBrowser: true },
		},
	];

	for (const c of cases) {
		test(c.name, () => assert.deepEqual(click(c.ui), c.want));
	}
});
