/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import type { LocalFile, LocalSelection, Problem } from './transferQueue';

/** Entry is the part of a FileSystemEntry, which is needed here. */
export interface Entry {
	readonly isFile: boolean;
	readonly name: string;
	file?(success: (file: File) => void, failure: (error: unknown) => void): void;
	createReader?(): { readEntries(success: (entries: Entry[]) => void, failure: (error: unknown) => void): void };
}

/** junk is created by an operating system within any folder, but nobody wants to have it elsewhere. */
const junk = new Set(['.DS_Store', 'Thumbs.db', 'desktop.ini']);

function localFile(file: File, path: string): LocalFile {
	return {
		// macOS tends to decompose the umlauts of a name, which then looks the same but is another one
		path: path.normalize('NFC'),
		size: file.size,
		type: file.type,
		modified: file.lastModified,
		read: (start, end) => file.slice(start, end).arrayBuffer(),
	};
}

function localFolder(path: string, problem?: Problem): LocalFile {
	return {
		path: path.normalize('NFC'),
		size: 0,
		type: '',
		modified: 0,
		dir: true,
		problem,
		read: async () => new ArrayBuffer(0),
	};
}

/** fromFiles is for the files of an input element, which may have picked a folder. */
export function fromFiles(files: File[]): LocalSelection {
	return {
		async *files() {
			for (const file of files) {
				const path = file.webkitRelativePath || file.name;
				if (path === file.name || !junk.has(file.name)) yield localFile(file, path);
			}
		},
	};
}

/** Dropped is what the user has dropped onto the page. */
export interface Dropped extends LocalSelection {
	/** names are those of the files and folders without the content of the folders. */
	names: string[];
}

/**
 * fromDrop has to be called within the event, because the browser forgets the files afterwards. The content of a
 * folder is read not before it is needed, and not at all, if folders are not possible.
 */
export function fromDrop(data: DataTransfer, directories: boolean): Dropped {
	const roots: (Entry | File)[] = [];
	for (const item of Array.from(data.items)) {
		if (item.kind !== 'file') continue;

		const root = (item.webkitGetAsEntry?.() as Entry | null) ?? item.getAsFile();
		if (root) roots.push(root);
	}

	return {
		names: roots.map((root) => root.name.normalize('NFC')),
		async *files() {
			for (const root of roots) {
				if (root instanceof File) yield localFile(root, root.name);
				else if (!root.isFile && !directories) yield localFolder(root.name, 'noFolders');
				else yield* walk(root, '');
			}
		},
	};
}

/** walk returns all files below the entry, but an empty folder as such. */
export async function* walk(entry: Entry, parent: string): AsyncGenerator<LocalFile> {
	const path = parent + entry.name;
	if (entry.isFile) {
		let file: LocalFile;
		try {
			file = localFile(await new Promise<File>((resolve, reject) => entry.file!(resolve, reject)), path);
		} catch {
			file = { ...localFolder(path, 'unreadable'), dir: false };
		}

		yield file;
		return;
	}

	let empty = true;
	try {
		const reader = entry.createReader!();
		for (;;) {
			// only a part of a large folder at once
			const entries = await new Promise<Entry[]>((resolve, reject) => reader.readEntries(resolve, reject));
			if (entries.length === 0) break;

			for (const child of entries) {
				if (child.isFile && junk.has(child.name)) continue;

				empty = false;
				yield* walk(child, path + '/');
			}
		}
	} catch {
		yield localFolder(path, 'unreadable');
		return;
	}

	if (empty) yield localFolder(path);
}
