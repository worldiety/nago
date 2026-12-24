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
import { test } from 'node:test';
import { formatBytes, remainingTime } from '../src/shared/transfer/format.ts';
import type { Entry } from '../src/shared/transfer/localFiles.ts';
import { fromDrop, fromFiles, walk } from '../src/shared/transfer/localFiles.ts';
import type { LocalFile } from '../src/shared/transfer/transferQueue.ts';

type Tree = { [name: string]: Tree | string | Error };

/** entryOf returns the tree like a browser, which reads a folder step by step. */
function entryOf(name: string, node: Tree | string | Error): Entry {
	if (typeof node === 'string') {
		return { isFile: true, name, file: (success) => success(new File([node], name, { lastModified: 1234 })) };
	}

	if (node instanceof Error) return { isFile: true, name, file: (_, failure) => failure(node) };

	return {
		isFile: false,
		name,
		createReader() {
			const children = Object.entries(node).map(([child, value]) => entryOf(child, value));
			return {
				readEntries(success, failure) {
					if (name === 'locked') failure(new Error('NotAllowedError'));
					else success(children.splice(0, 100));
				},
			};
		},
	};
}

async function all(files: AsyncIterable<LocalFile>): Promise<LocalFile[]> {
	const res: LocalFile[] = [];
	for await (const file of files) res.push(file);
	return res;
}

function describeFile({ path, dir, problem }: LocalFile): string {
	return [path, dir ? 'dir' : '', problem ?? ''].filter((s) => s !== '').join(' ');
}

test('walk returns the files of a folder with their paths', async () => {
	const files = await all(
		walk(
			entryOf('photos', {
				'a.txt': 'hello',
				'.DS_Store': 'x',
				'2026': { 'o\u0308.jpg': '', 'deep': { er: { 'c.txt': 'c' } } },
				'empty': {},
				'junk': { 'Thumbs.db': 'x', '.DS_Store': '' },
				'broken': new Error('NotFoundError'),
				'locked': { hidden: 'x' },
			}),
			''
		)
	);
	assert.deepEqual(files.map(describeFile), [
		// an object of JavaScript has its numbers first
		'photos/2026/\u00f6.jpg',
		'photos/2026/deep/er/c.txt',
		'photos/a.txt',
		'photos/empty dir',
		'photos/junk dir',
		'photos/broken unreadable',
		'photos/locked dir unreadable',
	]);

	const hello = files[2];
	assert.deepEqual([hello.size, hello.modified], [5, 1234]);
	assert.equal(new TextDecoder().decode(await hello.read(1, 3)), 'el');
});

test('walk reads all entries of a large folder', async () => {
	const files = await all(
		walk(entryOf('f', Object.fromEntries(Array.from({ length: 250 }, (_, i) => [`${i}`, '']))), '')
	);
	assert.equal(files.length, 250);
});

test('fromDrop does not read a folder, if folders are not possible', async () => {
	const item = (entry: Entry | null, file?: File) => ({
		kind: 'file',
		webkitGetAsEntry: () => entry,
		getAsFile: () => file ?? null,
	});
	const data = {
		items: [
			item(entryOf('photos', { 'a.txt': 'hello' })),
			item(entryOf('b.txt', 'b')),
			item(null, new File(['c'], 'c.txt')),
			item(null, new File([''], 'a\u0308.txt')),
			{ kind: 'string' },
		],
	} as unknown as DataTransfer;

	const dropped = fromDrop(data, true);
	assert.deepEqual(dropped.names, ['photos', 'b.txt', 'c.txt', '\u00e4.txt']);
	assert.deepEqual((await all(dropped.files())).map(describeFile), ['photos/a.txt', 'b.txt', 'c.txt', '\u00e4.txt']);
	assert.deepEqual((await all(fromDrop(data, false).files())).map(describeFile), [
		'photos dir noFolders',
		'b.txt',
		'c.txt',
		'\u00e4.txt',
	]);
});

test('fromFiles keeps the folder of a picked one and composes umlauts', async () => {
	const picked = new File(['x'], 'a\u0308.txt');
	Object.defineProperty(picked, 'webkitRelativePath', { value: 'dir/a\u0308.txt' });
	const junk = new File(['x'], '.DS_Store');
	Object.defineProperty(junk, 'webkitRelativePath', { value: 'dir/.DS_Store' });
	const files = await all(fromFiles([picked, junk, new File([''], '.DS_Store'), new File([''], 'b.txt')]).files());
	assert.deepEqual(
		files.map(describeFile),
		['dir/\u00e4.txt', '.DS_Store', 'b.txt'],
		'a picked file is always meant'
	);
});

test('formatBytes', () => {
	const rows: [number, string][] = [
		[0, '0 B'],
		[1023, '1.023 B'],
		[1024, '1 KiB'],
		[1536, '1,5 KiB'],
		[1024 * 1024 - 1, '1 MiB'],
		[16 << 20, '16 MiB'],
		[3.25 * 1024 ** 4, '3,3 TiB'],
		[5000 * 1024 ** 5, '5.000 PiB'],
	];
	for (const [bytes, want] of rows) assert.equal(formatBytes(bytes, 'de'), want);
});

test('remainingTime', () => {
	const rows: [number, string, number][] = [
		[0, 'seconds', 5],
		[11, 'seconds', 15],
		[51, 'minutes', 1],
		[61, 'minutes', 2],
		[90 * 60, 'minutes', 90],
		[91 * 60, 'hours', 2],
		[36 * 3600, 'hours', 36],
		[37 * 3600, 'days', 2],
	];
	for (const [seconds, unit, n] of rows) assert.deepEqual(remainingTime(seconds), { unit, n });
});
