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
 * contain, how far the entries have been shifted to make space. The horizontal ones begin at the start of the reading
 * direction, so that only the shifts depend on it.
 */

/** Box is an entry of a list. */
export interface Box {
	id: string;
	start: number;
	top: number;
	width: number;
	height: number;
	/** natural is the height without the larger entries beside it, if that is another one. */
	natural?: number;
	/** row is the height above a list within the entry, or undefined without such a list, see intoAt. */
	row?: number;
}

/**
 * Layout tells, how a list arranges its entries: one below the other, in a single row, in rows, which wrap, or in columns
 * of the same width.
 */
export type Layout = 'column' | 'row' | 'wrap' | { columns: number; width: number };

/** Area is a list with all its entries, also the dragged one, if it is in there. */
export interface Area {
	id: string;
	layout: Layout;
	boxes: readonly Box[];
	gap: number;
	/** width is the space for the entries. */
	width: number;
	/** rtl tells, that the list is read from right to left. */
	rtl: boolean;
}

/** Target is, where the dragged entry goes. */
export interface Target {
	to: Area;
	/** before is the id of the entry, before which it goes, or empty for the end. */
	before: string;
	/** inside tells, that the list to is within an entry of the list, from which the dragged entry comes. */
	inside?: boolean;
}

/** Shift is, how far an entry gives way, in the coordinates of the window. */
export interface Shift {
	x: number;
	y: number;
	/** grows is, how much higher the entry becomes, because it gets the height of another row of a grid. */
	grows?: number;
}

/** Slot is the free place, at which the dragged entry will stand. */
export interface Slot {
	list: string;
	/** rtl tells, that start is the distance to the right edge. */
	rtl: boolean;
	start: number;
	top: number;
	width: number;
	height: number;
}

/** Space tells, how the entries make space for the dragged one. */
export interface Space {
	/** shifts are those of the entries, which do not stay at their place, by their id. */
	shifts: ReadonlyMap<string, Shift>;
	slot: Slot;
	/** extra is, by how much the list of the slot grows. */
	extra: { width: number; height: number };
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

/** Along its edges, an entry, which takes others, leaves them to the list, so that they can stand before and behind it. */
const EDGE_PX = { column: 12, beside: 16 };

/**
 * placeAt returns the id of the entry, before which the dragged one is inserted at a point, or an empty string for the
 * end. Each point has a place.
 *
 * In a column or a row, an entry gives way, once the pointer has passed its middle. In a grid, the dragged entry takes the
 * place of the one below the pointer, so that its free place is there as well.
 */
export function placeAt(area: Area, dragged: string, intoIds: ReadonlySet<string>, x: number, y: number): string {
	const { boxes, layout } = area;
	if (layout === 'column') return boxes.find((b) => b.id !== dragged && y < b.top + b.height / 2)?.id ?? '';
	if (layout === 'row') return boxes.find((b) => b.id !== dragged && x < b.start + b.width / 2)?.id ?? '';

	const rows = rowsOf(boxes);
	const last = rows[rows.length - 1];
	if (!last || y > last.bottom + area.gap) return '';

	const row = rows.find((r, i) => r === last || y < (r.bottom + rows[i + 1].top) / 2)!;
	const inRow = boxes.slice(row.from, row.to).findIndex((b) => x < b.start + b.width + area.gap / 2);
	const at = inRow < 0 ? row.to - 1 : row.from + inRow;
	const box = boxes[at];
	const behind = (i: number) => boxes.slice(i + 1).find((b) => b.id !== dragged)?.id ?? '';
	if (box.id === dragged) return behind(at);

	const own = boxes.findIndex((b) => b.id === dragged);
	const secondHalf = x >= box.start + box.width / 2;
	// an entry of another list has no place here yet, and one, which takes others, must not run away from the pointer
	const after = inRow < 0 || (own < 0 || intoIds.has(box.id) ? secondHalf : at > own);
	return after ? behind(at) : box.id;
}

interface Row {
	/** from and to are the indices of the first entry and of the one behind the last. */
	from: number;
	to: number;
	top: number;
	bottom: number;
}

/** rowsOf returns the rows of a grid or of a list, which wraps. */
function rowsOf(boxes: readonly Box[]): Row[] {
	const rows: Row[] = [];
	boxes.forEach((b, i) => {
		const row = rows[rows.length - 1];
		if (!row || b.start <= boxes[i - 1].start) {
			rows.push({ from: i, to: i + 1, top: b.top, bottom: b.top + b.height });
			return;
		}
		row.to = i + 1;
		row.top = Math.min(row.top, b.top);
		row.bottom = Math.max(row.bottom, b.top + b.height);
	});
	return rows;
}

/** besideAbove returns the index of the entry in the row above or below another one, which is closest to it, or -1. */
export function besideAbove(boxes: readonly Box[], index: number, above: boolean): number {
	const rows = rowsOf(boxes);
	const row = rows[rows.findIndex((r) => index >= r.from && index < r.to) + (above ? -1 : 1)];
	if (!row) return -1;

	const middle = (b: Box) => b.start + b.width / 2;
	const distance = (i: number) => Math.abs(middle(boxes[i]) - middle(boxes[index]));
	let best = row.from;
	for (let i = row.from; i < row.to; i++) if (distance(i) < distance(best)) best = i;
	return best;
}

/**
 * intoAt returns the entry of the ids, into which the dragged one is dropped at a point, or an empty string. It counts,
 * where the entries are shown, i.e. with the shifts, because the user aims at them. Above a list within the entry, only
 * the row belongs to it.
 */
export function intoAt(
	area: Area,
	ids: ReadonlySet<string>,
	shifts: ReadonlyMap<string, Shift> | undefined,
	x: number,
	y: number
): string {
	for (const b of area.boxes) {
		if (!ids.has(b.id)) continue;
		const shift = shifts?.get(b.id);
		const dx = x - b.start - (shift ? (area.rtl ? -shift.x : shift.x) : 0);
		const dy = y - b.top - (shift?.y ?? 0);
		const height = b.row ?? b.height + (shift?.grows ?? 0);
		let edgeX = 0;
		let edgeY = 0;
		if (area.layout === 'column') edgeY = Math.min(height / 4, EDGE_PX.column);
		else edgeX = Math.min(b.width / 4, EDGE_PX.beside);
		// the list within the entry begins directly below the row
		const bottom = b.row === undefined ? height - edgeY : height;
		if (dx >= edgeX && dx <= b.width - edgeX && dy >= edgeY && dy <= bottom) return b.id;
	}
	return '';
}

/**
 * makeSpace returns, how the entries make space, if the dragged entry goes from the list home to the target. Without a
 * target, its own place stays free.
 */
export function makeSpace(home: Area, dragged: string, target: Target | null): Space | null {
	const own = home.boxes.find((b) => b.id === dragged);
	if (!own) return null;

	const shifts = new Map<string, Shift>();
	const to = target?.to ?? home;
	// the entries behind the dragged one fill the gap, which it leaves, unless they would move the target away from the pointer
	if (target && to.id !== home.id && !target.inside) {
		rearrange(
			home,
			home.boxes.filter((b) => b !== own),
			shifts
		);
	}

	let boxes = to.boxes;
	let index = boxes.indexOf(own);
	if (target) {
		const rest = boxes.filter((b) => b.id !== dragged);
		index = target.before ? rest.findIndex((b) => b.id === target.before) : rest.length;
		if (index < 0) index = rest.length;
		boxes = [...rest.slice(0, index), own, ...rest.slice(index)];
	}
	const { before, after } = rearrange(to, boxes, shifts);
	return {
		shifts,
		slot: { list: to.id, rtl: to.rtl, ...after.places[index] },
		extra: {
			width: to.layout === 'row' ? Math.max(after.width - before.width, 0) : 0,
			height: Math.max(after.height - before.height, 0),
		},
	};
}

/** rearrange adds the shifts, which lead from the entries of the list to the given ones. */
function rearrange(area: Area, boxes: readonly Box[], shifts: Map<string, Shift>) {
	const before = arrange(area, area.boxes);
	const after = arrange(area, boxes);
	const places = new Map(area.boxes.map((b, i) => [b.id, before.places[i]]));
	boxes.forEach((b, i) => {
		const from = places.get(b.id);
		if (!from) return;
		const x = after.places[i].start - from.start;
		const y = after.places[i].top - from.top;
		const grows = typeof area.layout === 'object' ? after.places[i].height - from.height : 0;
		// the positions are sums of fractions
		if (![x, y, grows].some((n) => Math.abs(n) > 0.01)) return;
		const shift: Shift = { x: area.rtl ? -x : x, y };
		if (Math.abs(grows) > 0.01) shift.grows = grows;
		shifts.set(b.id, shift);
	});
	return { before, after };
}

/** arrange returns, where the browser places entries of the given sizes within the list, and the size of all of them. */
function arrange(area: Area, boxes: readonly Box[]) {
	const { layout, gap } = area;
	const places: Omit<Slot, 'list' | 'rtl'>[] = [];
	let start = 0;
	let top = 0;
	let row = 0;
	let rowHeight = 0;
	let width = 0;

	// beside a larger entry, the others of a row or of a grid have the same height
	const closeRow = () => {
		if (layout !== 'row' && typeof layout === 'string') return;
		for (let i = row; i < places.length; i++) places[i].height = rowHeight;
	};
	boxes.forEach((b, i) => {
		const size = layout === 'column' ? area.width : typeof layout === 'object' ? layout.width : b.width;
		let wraps = i > 0 && layout === 'column';
		if (typeof layout === 'object') wraps = i > 0 && i % layout.columns === 0;
		// the widths have been measured, and their sum may be a fraction more than it is
		if (layout === 'wrap') wraps = start > 0 && start + size > area.width + 0.1;
		if (wraps) {
			closeRow();
			top += rowHeight + gap;
			start = 0;
			row = i;
			rowHeight = 0;
		}
		const height = b.natural ?? b.height;
		places.push({ start, top, width: size, height });
		width = Math.max(width, start + size);
		start += size + gap;
		rowHeight = Math.max(rowHeight, height);
	});
	closeRow();
	return { places, width, height: top + rowHeight };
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
