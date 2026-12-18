/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { shallowRef } from 'vue';
import { accepts, find, type Found, type Order, type Place } from '@/components/dragdrop/dragOrder';
import { type Column, makeSpace, nearest, placeAt, type Rect, type Space } from '@/components/dragdrop/dragPlaces';
import type { ListEntry, ScopeList } from '@/components/dragdrop/dragScope';
import { cancelDrag, pressForDrag } from '@/components/shared/drag/dragGesture';

/** MEASURE_MS is how long the places of the entries are used, before they are measured again, e.g. for a late image. */
const MEASURE_MS = 250;

/** CancelReason tells, why an entry stays, where it is: the user canceled, the list forbids it or it has gone. */
export type CancelReason = 'canceled' | 'forbidden' | 'gone';

/** ListDragHost is the scope, in which the user drags. */
export interface ListDragHost {
	/** lists returns the lists on the page. */
	lists(): readonly ScopeList[];
	/** order returns the entries, as the user sees them. */
	order(): Order<ListEntry>;
	itemElement(item: string): HTMLElement | undefined;
	started(found: Found<ListEntry>): void;
	dropped(item: string, place: Place): void;
	/** canceled gets the list, which forbids the entry. */
	canceled(item: string, reason: CancelReason, list?: ScopeList): void;
}

interface DragState {
	item: string;
	place: Place | null;
	space: Space | null;
	forbidden: string;
}

const IDLE: DragState = { item: '', place: null, space: null, forbidden: '' };

/**
 * ListDrag drags an entry with the pointer. It changes no element of the page: it measures the lists and tells, how the
 * entries make space. The components show it, and the order changes with the drop.
 */
export class ListDrag {
	/** state is reactive, like landing, the id of the entry, to whose place the preview flies after the drop. */
	readonly state = shallowRef<DragState>(IDLE);
	readonly landing = shallowRef('');

	private readonly host: ListDragHost;
	private readonly columns = new Map<ScopeList, Column>();
	private measuredAt = 0;
	private gone = false;

	constructor(host: ListDragHost) {
		this.host = host;
	}

	/** press begins with the press of a pointer on the entry or on its grip. */
	press(e: PointerEvent, item: string, el: HTMLElement, grip: boolean) {
		pressForDrag(
			e,
			el,
			{
				start: () => this.start(item),
				move: (x, y) => this.move(x, y),
				drop: () => this.drop(),
				cancel: () => this.cancel(),
				landing: () => this.host.itemElement(item) ?? null,
				landed: () => {
					if (this.landing.value === item) this.landing.value = '';
				},
			},
			{ grip, lifted: true }
		);
	}

	/** refresh is called after each rendering. The drag goes on, unless the entry has gone or cannot be moved any more. */
	refresh() {
		this.measuredAt = 0;
		if (!this.state.value.item) return;

		const found = find(this.host.order(), this.state.value.item);
		if (found && !found.entry.fixed) return;
		this.gone = true;
		cancelDrag();
	}

	/** stop ends a drag, because the scope disappears. */
	stop() {
		if (this.state.value.item) cancelDrag();
	}

	private start(item: string) {
		const found = find(this.host.order(), item);
		if (!found) return;

		this.gone = false;
		this.measuredAt = 0;
		this.landing.value = '';
		this.state.value = { ...IDLE, item };
		this.host.started(found);
	}

	private move(x: number, y: number) {
		const state = this.state.value;
		const found = find(this.host.order(), state.item);
		const home = found && this.host.lists().find((l) => l.id === found.list);
		if (!home) return;

		const measured = this.measure();
		const target = this.listAt(x, y, found);
		let place: Place | null = null;
		if (target?.allowed) {
			const { list } = target;
			const el = list.el!;
			const top = y - el.getBoundingClientRect().top - el.clientTop + el.scrollTop;
			place = { to: list.id, before: placeAt(this.column(list).boxes, state.item, top) };
		}
		const forbidden = target && !target.allowed ? target.list.id : '';

		const same = place?.to === state.place?.to && place?.before === state.place?.before;
		if (same && forbidden === state.forbidden && state.space && !measured) return;

		const space = makeSpace(
			this.column(home),
			state.item,
			place && {
				to: this.column(target!.list),
				before: place.before,
				inside: target!.list !== home && home.el!.contains(target!.list.el),
			}
		);
		this.state.value = { item: state.item, place, forbidden, space };
		document.documentElement.classList.toggle('drag-forbidden', !!forbidden);
	}

	private drop() {
		const { item, place, forbidden } = this.state.value;
		this.end(item);
		if (place) this.host.dropped(item, place);
		else if (forbidden) {
			const list = this.host.lists().find((l) => l.id === forbidden);
			this.host.canceled(item, 'forbidden', list);
		} else this.host.canceled(item, 'canceled');
	}

	private cancel() {
		const { item } = this.state.value;
		this.end(item);
		this.host.canceled(item, this.gone ? 'gone' : 'canceled');
	}

	private end(item: string) {
		this.state.value = IDLE;
		this.landing.value = item;
		this.columns.clear();
		document.documentElement.classList.remove('drag-forbidden');
	}

	/**
	 * listAt returns the list, to which a point belongs. The innermost list at the point, which accepts the entry, wins. The
	 * entry cannot go into a list within itself.
	 */
	private listAt(x: number, y: number, found: Found<ListEntry>): { list: ScopeList; allowed: boolean } | null {
		const own = this.host.itemElement(found.entry.id);
		const lists = this.host.lists().filter((l) => !own?.contains(l.el));
		let forbidden: ScopeList | undefined;
		for (let el = document.elementFromPoint(x, y); el; el = el.parentElement) {
			const list = lists.find((l) => l.el === el);
			if (!list) continue;
			if (accepts(list, found)) return { list, allowed: true };
			forbidden ??= list;
		}
		if (forbidden) return { list: forbidden, allowed: false };

		const visible = lists.map((list) => ({ list, rect: visibleRect(list.el!) }));
		const near = nearest(
			visible.filter(({ rect }) => rect.right > rect.left && rect.bottom > rect.top),
			x,
			y
		);
		return near && { list: near.list, allowed: accepts(near.list, found) };
	}

	/** measure forgets the places after a while and tells, whether it did. */
	private measure(): boolean {
		const now = performance.now();
		if (this.measuredAt && now - this.measuredAt < MEASURE_MS) return false;
		this.measuredAt = now;
		this.columns.clear();
		return true;
	}

	private column(list: ScopeList): Column {
		let column = this.columns.get(list);
		if (!column) {
			const style = getComputedStyle(list.el!);
			const boxes = [];
			for (const { id } of this.host.order().get(list.id) ?? []) {
				// unlike the bounding rectangle, the offset does not contain, how far the entry has been shifted
				const el = this.host.itemElement(id);
				if (el) boxes.push({ id, top: el.offsetTop, height: el.offsetHeight });
			}
			column = { id: list.id, boxes, gap: parseFloat(style.rowGap) || 0, top: parseFloat(style.paddingTop) || 0 };
			this.columns.set(list, column);
		}
		return column;
	}
}

/** visibleRect is the part of the element, which no scroller around it hides. */
function visibleRect(el: HTMLElement): Rect {
	const { left, top, right, bottom } = el.getBoundingClientRect();
	const visible = {
		left: Math.max(left, 0),
		top: Math.max(top, 0),
		right: Math.min(right, window.innerWidth),
		bottom: Math.min(bottom, window.innerHeight),
	};
	for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
		if (getComputedStyle(p).overflow === 'visible') continue;
		const clip = p.getBoundingClientRect();
		visible.left = Math.max(visible.left, clip.left);
		visible.top = Math.max(visible.top, clip.top);
		visible.right = Math.min(visible.right, clip.right);
		visible.bottom = Math.min(visible.bottom, clip.bottom);
	}
	return visible;
}
