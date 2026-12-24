/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { shallowRef } from 'vue';
import { fromDrop } from './localFiles';
import type { Failure, Target } from './transferQueue';
import { transferFiles, transferQueue } from './transfers';

/** FileDropTarget is an area of the page, which receives the files of the desktop. */
export interface FileDropTarget {
	/** target is undefined, while the area accepts nothing. */
	readonly target: Target | undefined;
	readonly multiple: boolean;
}

const areas = new Map<EventTarget, FileDropTarget>();

/** fileDropTarget is the area below the dragged files. */
export const fileDropTarget = shallowRef<FileDropTarget | null>(null);

/** staleMillis is, after which time without an event the files are not dragged anymore. */
const staleMillis = 700;

let stale: ReturnType<typeof setTimeout> | undefined;
/** ownDrag tells, that something of the page itself is dragged. The browser offers e.g. an image as a file as well. */
let ownDrag = false;

function dragsFiles(event: DragEvent): boolean {
	return !ownDrag && !!event.dataTransfer?.types.includes('Files');
}

function areaOf(event: DragEvent): FileDropTarget | null {
	for (const element of event.composedPath()) {
		const area = areas.get(element);
		if (area) return area.target ? area : null;
	}

	return null;
}

function leave(): void {
	clearTimeout(stale);
	fileDropTarget.value = null;
}

/**
 * onDrag marks the area below the pointer. It does not count the events of entering and leaving elements, which get
 * out of step, as soon as an element is rendered again. A browser repeats this event, as long as the user drags.
 */
function onDrag(event: DragEvent): void {
	if (event.defaultPrevented || !dragsFiles(event)) return;

	// Otherwise, the browser opens the file, if the user misses the area, and the application is gone.
	event.preventDefault();
	const area = areaOf(event);
	event.dataTransfer!.dropEffect = area ? 'copy' : 'none';
	if (fileDropTarget.value !== area) fileDropTarget.value = area;
	clearTimeout(stale);
	stale = setTimeout(leave, staleMillis);
}

function onDrop(event: DragEvent): void {
	leave();
	if (event.defaultPrevented || !dragsFiles(event)) return;

	event.preventDefault();
	const area = areaOf(event);
	const target = area?.target;
	if (!area || !target) return;

	const dropped = fromDrop(event.dataTransfer!, target.directories);
	if (dropped.names.length > 1 && !area.multiple) {
		transferQueue.refuse(...dropped.names.map((path): Failure => ({ path, problem: 'onlyOne' })));
		return;
	}

	// a copy, because the area may belong to another target after the next rendering
	if (dropped.names.length > 0) void transferFiles(dropped, { ...target });
}

function onDragLeave(event: DragEvent): void {
	// Most likely, the pointer has left the window. Otherwise, the next event follows at once.
	if (event.relatedTarget !== null || !fileDropTarget.value) return;

	clearTimeout(stale);
	stale = setTimeout(leave, 100);
}

function onOwnDragStart(): void {
	ownDrag = true;
}

/** onOwnDragEnd is also called by any move of the pointer, because the dragged element may be gone meanwhile. */
function onOwnDragEnd(): void {
	ownDrag = false;
}

const listeners: [string, (event: DragEvent) => void][] = [
	['dragenter', onDrag],
	['dragover', onDrag],
	['dragleave', onDragLeave],
	['drop', onDrop],
	['dragstart', onOwnDragStart],
	['dragend', onOwnDragEnd],
	['pointermove', onOwnDragEnd],
];

/** registerFileDropTarget lets the user drop files onto the element, until the returned function is called. */
export function registerFileDropTarget(element: HTMLElement, area: FileDropTarget): () => void {
	if (areas.size === 0) {
		for (const [name, listener] of listeners) window.addEventListener(name, listener as EventListener);
	}

	areas.set(element, area);
	return () => {
		areas.delete(element);
		if (fileDropTarget.value === area) leave();
		if (areas.size === 0) {
			for (const [name, listener] of listeners) window.removeEventListener(name, listener as EventListener);
		}
	};
}
