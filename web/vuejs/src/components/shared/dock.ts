/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/**
 * A dock (ModalTypeDock) is a column at the right edge of the window over its full height, which an application
 * registers, e.g. for an assistant beside the page. Its content lives in the container #ora-dock (see App.vue). While
 * at least one dock is mounted, the width of all columns is set as the CSS variable --ora-dock-width on the document
 * element. The regular content, dialogs, overlays and notifications keep that width free. Without a dock, the
 * variable is not set and nothing changes.
 *
 * The functions only use a few members of the DOM types, so that node can test them with plain objects.
 */

/** DOCK_CONTAINER_ID is the id of the container, which holds the content of all docks. */
export const DOCK_CONTAINER_ID = 'ora-dock';

/** DOCK_CONTAINER_SELECTOR selects the container of the docks. */
export const DOCK_CONTAINER_SELECTOR = `#${DOCK_CONTAINER_ID}`;

/** DOCK_WIDTH_PROPERTY is the CSS variable on the document element, which holds the width of all docks. */
export const DOCK_WIDTH_PROPERTY = '--ora-dock-width';

/** DEFAULT_DOCK_WIDTH is the width of a dock, for which the backend sends none (ui.DefaultDockWidth). */
export const DEFAULT_DOCK_WIDTH = '20rem';

/**
 * CAPTURE_EXCLUDE_ATTRIBUTE marks an element, which a screenshot leaves out together with its descendants (see
 * Modal.captureExcluded and screenshot.ts).
 */
export const CAPTURE_EXCLUDE_ATTRIBUTE = 'data-ora-capture-exclude';

/** CAPTURE_EXCLUDED_SELECTOR matches all elements, which a screenshot leaves out: the docks and marked elements. */
export const CAPTURE_EXCLUDED_SELECTOR = `${DOCK_CONTAINER_SELECTOR}, [${CAPTURE_EXCLUDE_ATTRIBUTE}]`;

/** ElementLike is the part of an Element, which the helpers use. */
export interface ElementLike {
	matches(selectors: string): boolean;
	closest(selectors: string): unknown;
}

/** isCaptureExcluded tells, whether a screenshot leaves the element out, because it or an ancestor is excluded. */
export function isCaptureExcluded(el: ElementLike): boolean {
	return el.closest(CAPTURE_EXCLUDED_SELECTOR) !== null;
}

/**
 * isCaptureExcludedRoot tells, whether the element itself starts an excluded subtree. A walk through the tree, which
 * skips such elements, never reaches an excluded one.
 */
export function isCaptureExcludedRoot(el: ElementLike): boolean {
	return el.matches(CAPTURE_EXCLUDED_SELECTOR);
}

/** dockColumnWidth returns the CSS width of a single column: the given width, but never more than the window. */
export function dockColumnWidth(width: string | undefined): string {
	const w = width && width.trim() !== '' ? width.trim() : DEFAULT_DOCK_WIDTH;
	return `min(${w}, 100vw)`;
}

/** totalDockWidth returns the CSS width of all columns side by side or undefined, if there is none. */
export function totalDockWidth(columns: readonly string[]): string | undefined {
	if (columns.length === 0) return undefined;
	if (columns.length === 1) return columns[0];

	return `calc(${columns.join(' + ')})`;
}

/** StyleTarget is the part of a CSSStyleDeclaration, which the registry uses. */
export interface StyleTarget {
	setProperty(property: string, value: string): void;
	removeProperty(property: string): unknown;
}

/**
 * DockRegistry tracks the mounted docks and keeps the CSS variable of their width up to date. The variable only
 * exists, while at least one dock is mounted.
 */
export class DockRegistry {
	private readonly columns = new Map<number, string>();
	private readonly style: StyleTarget;
	private readonly onChange?: (active: boolean) => void;
	private lastId = 0;

	// no parameter properties, so that node can strip the types of this file
	constructor(style: StyleTarget, onChange?: (active: boolean) => void) {
		this.style = style;
		this.onChange = onChange;
	}

	/** add registers a mounted dock with the given width and returns its handle. */
	add(width: string | undefined): number {
		const id = ++this.lastId;
		this.columns.set(id, dockColumnWidth(width));
		this.apply();
		return id;
	}

	/** update changes the width of a registered dock. An unknown handle is ignored. */
	update(id: number, width: string | undefined): void {
		if (!this.columns.has(id)) return;

		this.columns.set(id, dockColumnWidth(width));
		this.apply();
	}

	/** remove unregisters the dock. An unknown handle is ignored. */
	remove(id: number): void {
		if (!this.columns.delete(id)) return;

		this.apply();
	}

	/** active tells, whether at least one dock is mounted. */
	get active(): boolean {
		return this.columns.size > 0;
	}

	/** width returns the CSS width of all docks or undefined, if there is none. */
	get width(): string | undefined {
		return totalDockWidth(Array.from(this.columns.values()));
	}

	private apply(): void {
		const width = this.width;
		if (width === undefined) {
			this.style.removeProperty(DOCK_WIDTH_PROPERTY);
		} else {
			this.style.setProperty(DOCK_WIDTH_PROPERTY, width);
		}

		this.onChange?.(width !== undefined);
	}
}
