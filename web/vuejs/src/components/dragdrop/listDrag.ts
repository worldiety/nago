/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { shallowRef } from 'vue';
import { accepts, find, type Found, type Order, type Place, takes } from '@/components/dragdrop/dragOrder';
import {
	type Area,
	type Box,
	intoAt,
	type Layout,
	makeSpace,
	nearest,
	placeAt,
	type Rect,
	type Space,
} from '@/components/dragdrop/dragPlaces';
import type { ListEntry, ScopeList } from '@/components/dragdrop/dragScope';
import { cancelDrag, pressForDrag } from '@/components/shared/drag/dragGesture';

/** MEASURE_MS is how long the places of the entries are used, before they are measured again, e.g. for a late image. */
const MEASURE_MS = 250;
/**
 * REST_MS is how long the pointer has to stay at a place, before the entries make space, if some of them take others.
 * Otherwise, a folder would run away from the pointer, which crosses other entries on the way to it.
 */
const REST_MS = 150;
/** OPEN_MS is how long the dragged entry is held over a folder, until that opens. */
const OPEN_MS = 800;

/** CancelReason tells, why an entry stays, where it is: the user canceled, the list forbids it or it has gone. */
export type CancelReason = 'canceled' | 'forbidden' | 'gone';

/** ListDragHost is the scope, in which the user drags. */
export interface ListDragHost {
	/** lists returns the lists on the page. */
	lists(): readonly ScopeList[];
	/** order returns the entries, as the user sees them. */
	order(): Order<ListEntry>;
	itemElement(item: string): HTMLElement | undefined;
	/** open shows the content of an entry, over which the dragged one is held. */
	open(entry: ListEntry): void;
	started(found: Found<ListEntry>): void;
	dropped(item: string, place: Place): void;
	/** canceled gets the list, which forbids the entry. */
	canceled(item: string, reason: CancelReason, list?: ScopeList): void;
}

interface DragState {
	item: string;
	/** place is, where a drop puts the entry. */
	place: Place | null;
	/** into is the entry, into which a drop puts it, or empty for a place between the others. */
	into: string;
	/** shown is the place, at which the entries make space. */
	shown: Place | null;
	space: Space | null;
	forbidden: string;
}

const IDLE: DragState = { item: '', place: null, into: '', shown: null, space: null, forbidden: '' };

/** Hit is, what the pointer is at. */
interface Hit {
	place: Place | null;
	into: string;
	forbidden: string;
	/** opens is the entry, which opens, if the pointer stays. */
	opens?: ListEntry;
}

function samePlace(a: Place | null, b: Place | null): boolean {
	return a?.to === b?.to && a?.before === b?.before;
}

/**
 * ListDrag drags an entry with the pointer. It changes no element of the page: it measures the lists and tells, how the
 * entries make space. The components show it, and the order changes with the drop.
 */
export class ListDrag {
	/** state is reactive, like landing, the id of the entry, to whose place the preview flies after the drop. */
	readonly state = shallowRef<DragState>(IDLE);
	readonly landing = shallowRef('');

	private readonly host: ListDragHost;
	private readonly areas = new Map<ScopeList, Area>();
	private measuredAt = 0;
	private gone = false;
	/** folders tells, that some entries take others. */
	private folders = false;
	/** into is the entry, into which the last drop put the dragged one. */
	private into = '';
	/** restingSince is, since when the pointer has been at the place of the state. */
	private restingSince = 0;
	private held = { item: '', since: 0, opened: false };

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
				landing: () => {
					const el = this.host.itemElement(item);
					if (el) return { el };
					// no list shows the content of the entry, into which it went
					const into = this.host.itemElement(this.into);
					return into ? { el: into, into: true } : null;
				},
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
		this.into = '';
		this.held = { item: '', since: 0, opened: false };
		this.measuredAt = 0;
		this.landing.value = '';
		this.state.value = { ...IDLE, item };
		this.host.started(found);
	}

	private move(x: number, y: number) {
		const state = this.state.value;
		const order = this.host.order();
		const lists = this.host.lists();
		const found = find(order, state.item);
		const home = found && lists.find((l) => l.id === found.list);
		if (!home) return;

		const now = performance.now();
		const measured = this.measure(now, order);
		const hit = this.hitAt(x, y, found, lists, order);
		this.hold(hit.opens, now);

		const { place, into, forbidden } = hit;
		if (!samePlace(place, state.place)) this.restingSince = now;
		// the entries stay, where they are, while the pointer is at one, which takes the dragged one, or on its way to it
		const crossing = this.folders && now - this.restingSince < REST_MS;
		const target = state.space && (into || crossing) ? state.shown : into ? null : place;
		const to = target && lists.find((l) => l.id === target.to);
		const shown = to ? target : null;

		const moved = measured || !state.space || !samePlace(shown, state.shown);
		if (!moved && samePlace(place, state.place) && into === state.into && forbidden === state.forbidden) return;

		const space = moved
			? makeSpace(
					this.area(home),
					state.item,
					shown && {
						to: this.area(to!),
						before: shown.before,
						inside: to !== home && home.el!.contains(to!.el),
					}
				)
			: state.space;
		this.state.value = { item: state.item, place, into, shown, forbidden, space };
		document.documentElement.classList.toggle('drag-forbidden', !!forbidden);
	}

	/** hold opens an entry, once the pointer has stayed there long enough. */
	private hold(entry: ListEntry | undefined, now: number) {
		if (this.held.item !== (entry?.id ?? '')) this.held = { item: entry?.id ?? '', since: now, opened: false };
		if (!entry || this.held.opened || now - this.held.since < OPEN_MS) return;
		this.held.opened = true;
		this.host.open(entry);
	}

	private drop() {
		const { item, place, into, forbidden } = this.state.value;
		this.end(item);
		this.into = into;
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
		this.areas.clear();
		document.documentElement.classList.remove('drag-forbidden');
	}

	/**
	 * hitAt returns, where the entry goes at a point. The innermost list there, which accepts it, wins, or an entry within
	 * that list, which takes it. The entry cannot go into a list within itself.
	 */
	private hitAt(
		x: number,
		y: number,
		found: Found<ListEntry>,
		lists: readonly ScopeList[],
		order: Order<ListEntry>
	): Hit {
		const own = this.host.itemElement(found.entry.id);
		const candidates = lists.filter((l) => !own?.contains(l.el));
		const path: ScopeList[] = [];
		for (let el = document.elementFromPoint(x, y); el; el = el.parentElement) {
			const list = candidates.find((l) => l.el === el);
			if (list) path.push(list);
		}

		const hit: Hit = { place: null, into: '', forbidden: '' };
		if (path.some((list) => this.hitList(hit, list, x, y, found, order))) return hit;

		// beside all lists, or beside those within one, which refuses the entry, e.g. below the cards in a column of a board
		const visible = candidates
			.filter((l) => path.length === 0 || (l !== path[0] && path[0].el!.contains(l.el)))
			.map((list) => ({ list, rect: visibleRect(list.el!) }))
			.filter(({ rect }) => rect.right > rect.left && rect.bottom > rect.top);
		const near = nearest(visible, x, y)?.list;
		if (!near || !this.hitList(hit, near, x, y, found, order)) hit.forbidden = (near ?? path[0])?.id ?? '';
		return hit;
	}

	/** hitList sets the place in the list at a point and tells, whether there is one, because the list accepts the entry. */
	private hitList(
		hit: Hit,
		list: ScopeList,
		x: number,
		y: number,
		found: Found<ListEntry>,
		order: Order<ListEntry>
	): boolean {
		const area = this.area(list);
		const point = pointWithin(list.el!, area, x, y);
		const entries = (order.get(list.id) ?? []).filter((e) => e.id && e.id !== found.entry.id);
		const at = (ids: ReadonlySet<string>) =>
			ids.size > 0 ? intoAt(area, ids, this.state.value.space?.shifts, point.x, point.y) : '';

		const opens = at(new Set(entries.filter((e) => e.ui.open).map((e) => e.id)));
		if (opens) hit.opens ??= entries.find((e) => e.id === opens);

		const taking = new Set(entries.filter((e) => takes(e, found)).map((e) => e.id));
		hit.into = at(taking);
		if (hit.into) hit.place = { to: hit.into, before: '' };
		else if (accepts(list, found))
			hit.place = { to: list.id, before: placeAt(area, found.entry.id, taking, point.x, point.y) };
		return !!hit.place;
	}

	/** measure forgets the places after a while and tells, whether it did. */
	private measure(now: number, order: Order<ListEntry>): boolean {
		if (this.measuredAt && now - this.measuredAt < MEASURE_MS) return false;
		this.measuredAt = now;
		this.folders = [...order.values()].some((entries) => entries.some((e) => e.into));
		this.areas.clear();
		return true;
	}

	private area(list: ScopeList): Area {
		let area = this.areas.get(list);
		if (!area) {
			area = this.measureArea(list);
			this.areas.set(list, area);
		}
		return area;
	}

	/** measureArea returns the places of the entries in the list, as if none of them had been shifted. */
	measureArea(list: ScopeList): Area {
		const el = list.el!;
		const style = getComputedStyle(el);
		const rtl = style.direction === 'rtl';
		const layout = layoutOf(list, el, style);
		const elements: HTMLElement[] = [];
		const boxes: Box[] = [];
		// the entries of a grid get the height of their own row, and nothing is painted in between
		el.classList.add('measuring');
		for (const { id } of this.host.order().get(list.id) ?? []) {
			const item = this.host.itemElement(id);
			if (!item) continue;
			// unlike the bounding rectangle, the offset does not contain, how far the entry has been shifted
			const width = item.offsetWidth;
			elements.push(item);
			boxes.push({
				id,
				start: rtl ? el.clientWidth - item.offsetLeft - width : item.offsetLeft,
				top: item.offsetTop,
				width: layout === 'wrap' ? parseFloat(getComputedStyle(item).width) || width : width,
				height: item.offsetHeight,
			});
		}
		for (const { el: inner } of this.host.lists()) {
			if (!inner || inner === el || !el.contains(inner)) continue;
			const i = elements.findIndex((e) => e.contains(inner));
			if (i < 0) continue;
			// a transform moves both of them
			const row = inner.getBoundingClientRect().top - elements[i].getBoundingClientRect().top;
			if (row > 0) boxes[i].row = Math.min(row, boxes[i].row ?? Infinity);
		}
		if (typeof layout === 'object') {
			el.style.alignItems = 'start';
			boxes.forEach((b, i) => (b.natural = elements[i].offsetHeight));
			el.style.alignItems = '';
		}
		el.classList.remove('measuring');
		const width = layout === 'wrap' ? parseFloat(style.width) || el.clientWidth : el.clientWidth;
		return { id: list.id, layout, boxes, gap: parseFloat(style.rowGap) || 0, width, rtl };
	}
}

/** layoutOf returns the layout of the list with the columns, which the browser has chosen. */
function layoutOf(list: ScopeList, el: HTMLElement, style: CSSStyleDeclaration): Layout {
	if (list.layout !== 'grid') return list.layout;
	const tracks = style.gridTemplateColumns.split(' ').map(parseFloat);
	// without columns, i.e. in an old browser, the entries stand one below the other
	return { columns: tracks.length, width: tracks[0] || el.clientWidth };
}

/** pointWithin returns a point of the window in the coordinates of the area. */
function pointWithin(el: HTMLElement, area: Area, x: number, y: number) {
	const rect = el.getBoundingClientRect();
	const left = x - rect.left - el.clientLeft;
	return { x: area.rtl ? el.clientWidth - left : left, y: y - rect.top - el.clientTop };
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
