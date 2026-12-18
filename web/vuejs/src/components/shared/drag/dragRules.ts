/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/**
 * The rules of dragging, which need no browser, so that node can test them with plain objects, see test/dragRules.test.ts.
 */

/** A mouse drags, once it has moved this far with the button held. Below, it is a click. */
export const MOUSE_DRAG_PX = 4;
/** A finger or a pen drags, once it has rested this long, so that a swipe still scrolls the page. */
export const TOUCH_HOLD_MS = 500;
/** A finger, which moves further before that, does not drag. At a grip, it drags from there on. */
export const TOUCH_SLOP_PX = 10;

/** SCROLL_EDGE_PX is the width of the zone at the edge of a scroller, within which a drag scrolls it. */
const SCROLL_EDGE_PX = 48;
/** SCROLL_BEYOND_PX is how far beyond the edge of a scroller a drag still scrolls it. */
const SCROLL_BEYOND_PX = 64;
/** SCROLL_MAX_SPEED is the speed at the edge in px per second. */
const SCROLL_MAX_SPEED = 900;

/** ElementLike is the part of an Element, which the rules use. */
export interface ElementLike {
	closest(selectors: string): ElementLike | null;
	contains(other: unknown): boolean;
}

/**
 * OWN_POINTER are elements, which need the pointer themselves: the user selects text, places the caret or moves a value.
 * Any other view, which follows the pointer, marks itself by the attribute data-no-drag, e.g. the week calendar. Buttons
 * and links are not among them: a press on them is a click, unless the pointer moves.
 */
const OWN_POINTER = [
	'input:not([type="checkbox"]):not([type="radio"]):not([type="button"]):not([type="submit"]):not([type="reset"])',
	'textarea',
	'select',
	'[contenteditable]:not([contenteditable="false"])',
	'video[controls]',
	'audio[controls]',
	'[data-no-drag]',
].join(', ');

/** keepsPointer tells, whether an element within the area, which has been pressed, needs the pointer itself. */
export function keepsPointer(target: ElementLike | null, area: ElementLike): boolean {
	const own = target?.closest(OWN_POINTER);
	return !!own && own !== area && area.contains(own);
}

/** DropArea is the part of a drag and drop area, which decides about a drop. */
export interface DropArea {
	readonly id: string;
	readonly canDrag: boolean;
	readonly canDrop: boolean;
	/** accepts are the ids, which can be dropped, or undefined for any id. */
	readonly accepts?: readonly string[];
}

/**
 * dropTarget returns the area, which gets the drop at a point, and whether it accepts the dragged id. The path contains
 * the areas at the point from the innermost to the outermost. The innermost area, which accepts the id, wins, so that a
 * folder within a column gets what is dropped on it, and the column gets what the folder does not take. The dragged area
 * itself and everything within it is no target.
 */
export function dropTarget<T extends DropArea>(
	path: readonly T[],
	dragId: string
): { area: T; allowed: boolean } | null {
	const self = path.findIndex((a) => a.canDrag && a.id === dragId);
	const areas = path.slice(self + 1).filter((a) => a.canDrop);
	const area = areas.find((a) => !a.accepts || a.accepts.includes(dragId));
	if (area) return { area, allowed: true };
	return areas.length > 0 ? { area: areas[0], allowed: false } : null;
}

/**
 * scrollSpeed returns the speed in px per second, by which a scroller between start and end scrolls along one axis, while
 * the pointer is at pos. It is negative towards the start, grows towards the edge and is zero away from it.
 */
export function scrollSpeed(pos: number, start: number, end: number): number {
	if (pos < start - SCROLL_BEYOND_PX || pos > end + SCROLL_BEYOND_PX) return 0;
	// the zones of a small scroller must leave space between them
	const edge = Math.min(SCROLL_EDGE_PX, (end - start) / 4);
	if (edge <= 0) return 0;
	if (pos < start + edge) return -SCROLL_MAX_SPEED * Math.min((start + edge - pos) / edge, 1) ** 2;
	if (pos > end - edge) return SCROLL_MAX_SPEED * Math.min((pos - end + edge) / edge, 1) ** 2;
	return 0;
}
