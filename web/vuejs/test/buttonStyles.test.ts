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
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

// A page has dozens of buttons, and each backdrop-filter costs a compositing layer, until Chrome leaves out parts of
// the page. The reasons and what to do instead are in the comment of buttons.css.
test('the button styles have no backdrop-filter', () => {
	const css = readFileSync(new URL('../src/assets/css/buttons.css', import.meta.url), 'utf8');
	const withoutComments = css.replace(/\/\*[\s\S]*?\*\//g, '');

	assert.match(withoutComments, /\.button-tertiary \{/);
	assert.doesNotMatch(withoutComments, /backdrop/);
});
