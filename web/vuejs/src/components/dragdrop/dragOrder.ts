/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/**
 * The order of the entries within the lists of a scope: what the server has rendered and on top of it the moves, which it
 * has not acknowledged yet. It needs no browser, so that node can test it, see test/dragOrder.test.ts.
 */

/** Entry is an entry of a list, as far as its order matters. An entry without an id takes no part in it. */
export interface Entry {
	readonly id: string;
	readonly kind: string;
	readonly fixed: boolean;
	/** into tells, that the entry takes others, e.g. a folder. */
	readonly into: boolean;
	/** accepts are the kinds, which it takes, or undefined for any. */
	readonly accepts?: readonly string[];
}

/** List is a list of a scope. */
export interface List<T extends Entry> {
	readonly id: string;
	readonly entries: readonly T[];
	/** accepts are the kinds of other lists, or undefined for any. */
	readonly accepts?: readonly string[];
}

/** Place is a place within a list: before another entry or at the end, if that is empty. */
export interface Place {
	/** to is a list or an entry, which takes others. Both have the same id, if the list shows the content of the entry. */
	to: string;
	before: string;
}

/** Move is a move of an entry. */
export interface Move extends Place {
	item: string;
}

/** Order are the entries of each list by its id. */
export type Order<T extends Entry> = ReadonlyMap<string, readonly T[]>;

/** Found is, where an entry stands. */
export interface Found<T extends Entry> {
	entry: T;
	list: string;
	index: number;
	entries: readonly T[];
}

/**
 * orderOf returns the order of the lists after the moves. An entry, which went into another one, whose content no list
 * shows, is in none of them. A move, which does not fit any more, changes nothing.
 */
export function orderOf<T extends Entry>(lists: Iterable<List<T>>, moves: readonly Move[]): Order<T> {
	const order = new Map<string, readonly T[]>();
	for (const list of lists) order.set(list.id, list.entries);

	for (const move of moves) {
		const found = find(order, move.item);
		const shown = order.has(move.to);
		if (!found || (!shown && !find(order, move.to)?.entry.into)) continue;
		order.set(
			found.list,
			found.entries.filter((e) => e !== found.entry)
		);
		if (!shown) continue;
		const to = order.get(move.to)!;
		const at = move.before ? to.findIndex((e) => e.id === move.before) : -1;
		order.set(move.to, at < 0 ? [...to, found.entry] : [...to.slice(0, at), found.entry, ...to.slice(at)]);
	}
	return order;
}

/** find returns the place of an entry. */
export function find<T extends Entry>(order: Order<T>, item: string): Found<T> | null {
	if (!item) return null;
	for (const [list, entries] of order) {
		const index = entries.findIndex((e) => e.id === item);
		if (index >= 0) return { entry: entries[index], list, index, entries };
	}
	return null;
}

/** accepts tells, whether the list takes the entry. Its own entries can always be moved within it. */
export function accepts<T extends Entry>(list: Pick<List<T>, 'id' | 'accepts'>, found: Found<T>): boolean {
	return found.list === list.id || !list.accepts || list.accepts.includes(found.entry.kind);
}

/** takes tells, whether the entry can be dropped into another one. */
export function takes<T extends Entry>(into: T, found: Found<T>): boolean {
	return into.into && into.id !== found.entry.id && accepts(into, found);
}

/** stays tells, whether the entry already stands at the place. */
export function stays<T extends Entry>(found: Found<T>, place: Place): boolean {
	return found.list === place.to && (found.entries[found.index + 1]?.id ?? '') === place.before;
}

/**
 * beforeAt returns the entry, before which another one must be inserted, to stand at the index. An entry without an id is
 * no neighbour, so the next one counts.
 */
export function beforeAt<T extends Entry>(entries: readonly T[], item: string, index: number): string {
	return (
		entries
			.filter((e) => e.id !== item)
			.slice(Math.max(index, 0))
			.find((e) => e.id)?.id ?? ''
	);
}
