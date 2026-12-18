/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/**
 * The geometry of the lists, whose entries make space for the dragged one. It needs no browser, so that node can test it
 * with plain numbers, see test/dragPlaces.test.ts. All places of entries are in the coordinates of their list and do not
 * contain, how far the entries have been shifted to make space.
 */

/** Box is an entry of a list. */
export interface Box {
	id: string;
	top: number;
	height: number;
}

/** Column is a list with its entries from top to bottom, also the dragged one, if it is in there. */
export interface Column {
	id: string;
	boxes: readonly Box[];
	gap: number;
	/** top is, where the first entry of an empty list stands. */
	top: number;
}

/** Target is, where the dragged entry goes. */
export interface Target {
	to: Column;
	/** before is the id of the entry, before which it goes, or empty for the end. */
	before: string;
	/** inside tells, that the list to is within an entry of the list, from which the dragged entry comes. */
	inside?: boolean;
}

/** Space tells, how the entries make space for the dragged one. */
export interface Space {
	/** shifts are the offsets of the entries, which do not stay at their place, by their id. */
	shifts: ReadonlyMap<string, number>;
	/** slot is the free place, at which the dragged entry will stand. */
	slot: { list: string; top: number; height: number };
	/** extra is the height, by which the list of the slot grows. */
	extra: number;
}

/** Rect is a part of the window. */
export interface Rect {
	left: number;
	top: number;
	right: number;
	bottom: number;
}

/** NEAR_PX is how far beside a list its places still count. */
const NEAR_PX = 32;

/**
 * placeAt returns the id of the entry, before which the dragged one is inserted at the height y, or an empty string for
 * the end. Each height has a place, because an entry gives way, once the pointer has passed its middle.
 */
export function placeAt(boxes: readonly Box[], dragged: string, y: number): string {
	return boxes.find((b) => b.id !== dragged && y < b.top + b.height / 2)?.id ?? '';
}

/**
 * makeSpace returns, how the entries make space, if the dragged entry goes from the list home to the target. Without a
 * target, its own place stays free.
 */
export function makeSpace(home: Column, dragged: string, target: Target | null): Space | null {
	const own = home.boxes.findIndex((b) => b.id === dragged);
	if (own < 0) return null;

	const height = home.boxes[own].height;
	const shifts = new Map<string, number>();
	if (!target) return { shifts, slot: { list: home.id, top: home.boxes[own].top, height }, extra: 0 };

	const { to, before } = target;
	const same = to.id === home.id;
	const rest = to.boxes.filter((b) => b.id !== dragged);
	const index = before ? rest.findIndex((b) => b.id === before) : rest.length;

	// the entries behind the dragged one fill the gap, which it leaves, unless they would move the target away from the pointer
	if (!target.inside) {
		home.boxes.forEach((b, i) => {
			if (i > own) shifts.set(b.id, -(height + home.gap));
		});
	}
	rest.forEach((b, i) => {
		if (i < index) return;
		const shift = (shifts.get(b.id) ?? 0) + height + to.gap;
		if (shift === 0) shifts.delete(b.id);
		else shifts.set(b.id, shift);
	});

	const previous = rest[index - 1];
	const top = previous ? previous.top + previous.height + (shifts.get(previous.id) ?? 0) + to.gap : to.top;
	const extra = same ? 0 : height + (rest.length > 0 ? to.gap : 0);
	return { shifts, slot: { list: to.id, top, height }, extra };
}

/**
 * nearest returns the list, to which a point beside all lists belongs: the closest one within a small distance. The space
 * above and below a list belongs to it as far as any other list of the scope reaches, so that a short column beside a
 * long one, or an empty one, can be hit everywhere.
 */
export function nearest<T extends { rect: Rect }>(lists: readonly T[], x: number, y: number): T | null {
	const top = Math.min(...lists.map((l) => l.rect.top));
	const bottom = Math.max(...lists.map((l) => l.rect.bottom));
	let best: T | null = null;
	let bestDistance = Infinity;
	for (const list of lists) {
		const { rect } = list;
		const dx = Math.max(rect.left - x, 0, x - rect.right);
		const dy = Math.max(rect.top - y, 0, y - rect.bottom);
		if (dx > NEAR_PX || (dy > NEAR_PX && (y < top || y > bottom))) continue;
		const distance = Math.hypot(dx, dy);
		if (distance < bestDistance) {
			best = list;
			bestDistance = distance;
		}
	}
	return best;
}
