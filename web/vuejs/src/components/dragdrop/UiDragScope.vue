<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import {
	computed,
	nextTick,
	onBeforeUnmount,
	onMounted,
	onUpdated,
	provide,
	ref,
	shallowReactive,
	shallowRef,
	watch,
} from 'vue';
import { useI18n } from 'vue-i18n';
import UiGeneric from '@/components/UiGeneric.vue';
import DragMenu, { type DragChoice } from '@/components/dragdrop/DragMenu.vue';
import {
	accepts,
	beforeAt,
	find,
	type Found,
	type Move,
	type Order,
	orderOf,
	type Place,
	stays,
	takes,
} from '@/components/dragdrop/dragOrder';
import { besideAbove } from '@/components/dragdrop/dragPlaces';
import { type DragScopeContext, dragScopeKey, type ListEntry, type ScopeList } from '@/components/dragdrop/dragScope';
import { type CancelReason, ListDrag } from '@/components/dragdrop/listDrag';
import { keepsPointer } from '@/components/shared/drag/dragRules';
import { randomID } from '@/components/shared/util';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import ConnectionHandler from '@/shared/network/connectionHandler';
import type { ConnectionState } from '@/shared/network/connectionState';
import { type DragScope, FunctionCallRequested, UpdateStateValueRequested } from '@/shared/proto/nprotoc_gen';

const props = defineProps<{
	ui: DragScope;
}>();

const { t } = useI18n();
const serviceAdapter = useServiceAdapter();

// --- lists ---

const registered = shallowReactive(new Map<string, ScopeList>());
const itemElements = new Map<string, HTMLElement>();
const grips = new Map<string, HTMLElement>();

function register<T>(map: Map<string, T>, id: string, value: T): () => void {
	map.set(id, value);
	// a new component may have taken the id already
	return () => {
		if (map.get(id) === value) map.delete(id);
	};
}

/** mounted returns the lists in the order of the page. */
function mounted(): ScopeList[] {
	return [...registered.values()].filter((l) => l.el).sort((a, b) => comparePosition(a.el!, b.el!));
}

function comparePosition(a: HTMLElement, b: HTMLElement): number {
	return a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1;
}

// --- order: the tree of the server and on top of it the moves, which it has not acknowledged yet ---

const pending = shallowRef<(Move & { seq: number })[]>([]);
// moved is the place, to which the user moved an entry by the keyboard and which is not confirmed yet
const moved = shallowRef<Move | null>(null);

const settled = computed(() => orderOf(registered.values(), pending.value));
// no list shows the content of the entry, into which the moved one would go, so that one stays visible, where it is
const movedInto = computed(() => (moved.value && !registered.has(moved.value.to) ? moved.value.to : ''));
const order = computed<Order<ListEntry>>(() =>
	moved.value && !movedInto.value ? orderOf(registered.values(), [...pending.value, moved.value]) : settled.value
);

let seq = 0;

function commit(item: string, place: Place) {
	const found = find(settled.value, item);
	if (!found || !props.ui.input) return;
	if (stays(found, place)) {
		announce(t('drag.unchanged', { entry: entryLabel(found.entry) }));
		return;
	}

	const seen = Number(props.ui.ack ?? 0);
	seq = Math.max(seq, seen) + 1;
	pending.value = [...pending.value, { seq, item, ...place }];
	const action = { seq, seen, item, from: found.list, ...place };
	serviceAdapter.sendEvent(new UpdateStateValueRequested(props.ui.input, 0, nextRID(), JSON.stringify(action)));
	if (find(settled.value, item)) announcePosition(item);
	else announceInto(found.entry, place.to);
}

// the tree with the number of a move contains it, or the server has rejected it and shows a message
watch(
	() => Number(props.ui.ack ?? 0),
	(ack) => {
		const left = pending.value.filter((m) => m.seq > ack);
		if (left.length !== pending.value.length) pending.value = left;
	}
);

function reset() {
	drag.stop();
	pending.value = [];
	moved.value = null;
	menu.value = null;
}

// another scope in the same place starts anew
watch(() => props.ui.input, reset);

// after a reconnect, the server shows its state: a move, which was on its way, is lost
let disconnected = false;

function onConnectionChanged(state: ConnectionState) {
	if (!state.connected) disconnected = true;
	else if (disconnected) {
		disconnected = false;
		reset();
	}
}

// --- announcements of a screen reader ---

const announcement = ref('');
const hintId = randomID();

function announce(text: string) {
	// the same text is only read again, if it differs
	announcement.value = announcement.value === text ? text + '\u00a0' : text;
}

/** rowText returns the text of an entry without the one of the lists within. */
function rowText(el?: HTMLElement): string {
	const copy = el?.cloneNode(true) as HTMLElement | undefined;
	copy?.querySelectorAll('[data-drag-list]').forEach((list) => list.remove());
	return copy?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
}

function entryLabel(entry: ListEntry): string {
	const text = entry.ui.label || rowText(itemElements.get(entry.id));
	if (!text) return t('drag.entry');
	return text.length > 80 ? text.slice(0, 80) + '…' : text;
}

function listLabel(list: ScopeList): string {
	if (list.label) return list.label;
	// a list with the content of an entry has the same id
	const owner = find(order.value, list.id);
	return owner?.entry.into ? entryLabel(owner.entry) : t('drag.list', { n: mounted().indexOf(list) + 1 });
}

function announceInto(entry: ListEntry, into: string) {
	const found = find(order.value, into);
	if (found) announce(t('drag.into', { entry: entryLabel(entry), list: entryLabel(found.entry) }));
}

function announcePosition(item: string) {
	const found = find(order.value, item);
	if (!found) return;

	const position = { entry: entryLabel(found.entry), n: found.index + 1, count: found.entries.length };
	if (registered.size < 2) announce(t('drag.position', position));
	else announce(t('drag.positionInList', { ...position, list: listLabel(registered.get(found.list)!) }));
}

// --- pointer ---

const drag = new ListDrag({
	lists: mounted,
	order: () => order.value,
	itemElement: (item) => itemElements.get(item),
	open(entry) {
		if (entry.ui.open) serviceAdapter.sendEvent(new FunctionCallRequested(entry.ui.open, nextRID()));
	},
	started(found) {
		menu.value = null;
		moved.value = null;
		announce(t('drag.started', { entry: entryLabel(found.entry) }));
	},
	dropped: commit,
	canceled(item, reason, list) {
		announce(cancelText(item, reason, list));
	},
});

function cancelText(item: string, reason: CancelReason, list?: ScopeList): string {
	const found = find(order.value, item);
	const entry = found ? entryLabel(found.entry) : t('drag.entry');
	if (reason === 'gone') return t('drag.gone', { entry });
	if (reason === 'forbidden' && list) return t('drag.forbidden', { entry, list: listLabel(list) });
	return t('drag.canceled');
}

function canMove(entry: ListEntry): boolean {
	return !!props.ui.input && !entry.fixed && !!entry.id;
}

function press(e: PointerEvent, entry: ListEntry, el: HTMLElement) {
	// a view within the entry, e.g. the grabber of a slider, has handled the press itself, if it has prevented the default
	if (!canMove(entry) || e.defaultPrevented) return;
	const target = e.target as Element | null;
	const grip = !!target && !!grips.get(entry.id)?.contains(target);
	if (grip || !keepsPointer(target, el)) drag.press(e, entry.id, el, grip);
}

// --- keyboard: alt and an arrow key at the grip move the entry, as the user sees it, then enter confirms it ---

function gripKeydown(e: KeyboardEvent, entry: ListEntry) {
	if (e.altKey && ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(e.key)) {
		e.preventDefault();
		menu.value = null;
		const place = nextPlace(entry.id, e.key);
		if (!place) {
			announce(t('drag.noFurther'));
			return;
		}
		moved.value = { item: entry.id, ...place };
		if (movedInto.value) announceInto(entry, movedInto.value);
		else announcePosition(entry.id);
		focusGrip(entry.id);
		return;
	}

	const move = moved.value;
	if (move?.item !== entry.id) return;
	if (e.key === 'Enter' || e.key === ' ') {
		e.preventDefault();
		moved.value = null;
		commit(move.item, { to: move.to, before: move.before });
		focusGrip(entry.id, move.to);
	} else if (e.key === 'Escape') {
		// a dialog around the list stays open
		e.preventDefault();
		e.stopPropagation();
		moved.value = null;
		announce(t('drag.canceled'));
		focusGrip(entry.id);
	}
}

/**
 * nextPlace returns the place of the entry after an arrow key. The keys along the list move it there, the others out of
 * the entry, which contains the list, into the one before it or to another list. In a grid, all four move it within.
 */
function nextPlace(item: string, key: string): Place | null {
	const found = find(order.value, item);
	const list = found && registered.get(found.list);
	if (!found || !list?.el) return null;

	const rtl = getComputedStyle(list.el).direction === 'rtl';
	const vertical = key === 'ArrowUp' || key === 'ArrowDown';
	const back = key === 'ArrowUp' || key === (rtl ? 'ArrowRight' : 'ArrowLeft');
	const column = list.layout === 'column';

	if (vertical === column) {
		const index = found.index + (back ? -1 : 1);
		return index >= 0 && index < found.entries.length ? placeIn(found, index) : null;
	}
	if (column) return (back ? placeBehindOwner(found, list) : placeInPrevious(found)) ?? placeBeside(found, back);

	const { boxes } = drag.measureArea(list);
	const at = boxes.findIndex((b) => b.id === item);
	const other = at < 0 ? -1 : besideAbove(boxes, at, back);
	if (other < 0) return placeBeside(found, back);
	return placeIn(
		found,
		found.entries.findIndex((e) => e.id === boxes[other].id)
	);
}

function placeIn(found: Found<ListEntry>, index: number): Place {
	return { to: found.list, before: beforeAt(found.entries, found.entry.id, index) };
}

/** placeBeside returns the place in the next or the last list of the page, which accepts the entry. */
function placeBeside(found: Found<ListEntry>, back: boolean): Place | null {
	const lists = mounted();
	const at = lists.findIndex((l) => l.id === found.list);
	const beside = back ? lists.slice(0, at).reverse() : lists.slice(at + 1);
	const list = beside.find((l) => canEnter(l, found));
	return list ? { to: list.id, before: beforeAt(order.value.get(list.id)!, found.entry.id, found.index) } : null;
}

/** placeBehindOwner returns the place behind the entry, which contains the list, e.g. to leave a folder. */
function placeBehindOwner(found: Found<ListEntry>, list: ScopeList): Place | null {
	const el = list.el!.closest<HTMLElement>('[data-drag-item]');
	const owner = movedInto.value ? find(order.value, movedInto.value) : find(order.value, el?.dataset.dragItem ?? '');
	if (!owner || (!movedInto.value && itemElements.get(owner.entry.id) !== el)) return null;

	const outer = registered.get(owner.list)!;
	if (!canEnter(outer, found)) return null;
	const before = owner.entries.slice(owner.index + 1).find((e) => e.id && e.id !== found.entry.id);
	return { to: outer.id, before: before?.id ?? '' };
}

/** placeInPrevious returns the place in the entry before, if that takes the other one. */
function placeInPrevious(found: Found<ListEntry>): Place | null {
	const previous = found.entries[found.index - 1];
	if (movedInto.value || !previous || !takes(previous, originOf(found))) return null;
	return { to: previous.id, before: '' };
}

/** originOf returns, where the entry really is, because its place by the keyboard is only a preview. */
function originOf(found: Found<ListEntry>): Found<ListEntry> {
	return find(settled.value, found.entry.id) ?? found;
}

/** canEnter tells, whether the entry can be moved into the list, which must not be within the entry. */
function canEnter(list: ScopeList, found: Found<ListEntry>): boolean {
	return accepts(list, originOf(found)) && !itemElements.get(found.entry.id)?.contains(list.el);
}

// focusing tells, that the grip loses the focus only, because its entry moves within the page
let focusing = false;

/** focusGrip sets the focus to the entry or to the other one, into which it went, so that the keyboard does not start anew. */
async function focusGrip(item: string, into = '') {
	focusing = true;
	await nextTick();
	(grips.get(item) ?? grips.get(into))?.focus();
	focusing = false;
}

function gripBlur(entry: ListEntry) {
	if (focusing || moved.value?.item !== entry.id) return;
	moved.value = null;
	announce(t('drag.canceled'));
}

// --- menu of the grip: each move also without dragging ---

const menu = shallowRef<{ item: string; grip: HTMLElement } | null>(null);

const choices = computed<DragChoice[]>(() => {
	const found = menu.value && find(settled.value, menu.value.item);
	if (!found) return [];

	const { entry, list, index, entries } = found;
	const to = (index: number) => ({ to: list, before: beforeAt(entries, entry.id, index) });
	const last = entries.length - 1;
	const column = registered.get(list)?.layout === 'column';
	const choices = [
		{ text: t(column ? 'drag.up' : 'drag.forward'), disabled: index === 0, place: to(index - 1) },
		{ text: t(column ? 'drag.down' : 'drag.back'), disabled: index === last, place: to(index + 1) },
		{ text: t('drag.first'), disabled: index === 0, place: to(0) },
		{ text: t('drag.last'), disabled: index === last, place: { to: list, before: '' } },
	];
	const el = itemElements.get(entry.id);
	const others = [];
	for (const l of registered.values()) {
		if (l.el && l.id !== list)
			others.push({ el: l.el, id: l.id, label: listLabel(l), disabled: !accepts(l, found) });
	}
	// the entries, whose content is not shown
	for (const e of [...settled.value.values()].flat()) {
		const into = itemElements.get(e.id);
		if (!e.into || !into || registered.has(e.id)) continue;
		others.push({ el: into, id: e.id, label: entryLabel(e), disabled: !takes(e, found) });
	}
	for (const other of others.sort((a, b) => comparePosition(a.el, b.el))) {
		if (el?.contains(other.el)) continue;
		choices.push({
			text: t('drag.toList', { list: other.label }),
			disabled: other.disabled,
			place: { to: other.id, before: '' },
		});
	}
	return choices;
});

function gripClick(entry: ListEntry, grip: HTMLElement) {
	menu.value = menu.value?.item === entry.id ? null : { item: entry.id, grip };
}

function choose(place: Place) {
	const item = menu.value!.item;
	menu.value = null;
	commit(item, place);
	focusGrip(item, place.to);
}

function closeMenu(focus: boolean) {
	const item = menu.value?.item;
	menu.value = null;
	if (focus && item) focusGrip(item);
}

// --- rendering ---

const context: DragScopeContext = {
	get active() {
		return !!props.ui.input;
	},
	register: (list) => register(registered, list.id, list),
	registerItem: (item, el) => register(itemElements, item, el),
	registerGrip: (item, el) => register(grips, item, el),
	entriesOf: (list) => order.value.get(list.id) ?? list.entries,
	get space() {
		return drag.state.value.space;
	},
	get into() {
		return drag.state.value.into || movedInto.value;
	},
	get forbidden() {
		return drag.state.value.forbidden;
	},
	messageAt(list) {
		if (!props.ui.message) return '';
		const at = registered.get(props.ui.messageList ?? '') ?? registered.values().next().value;
		return at === list ? props.ui.message : '';
	},
	isDragged: (item) => !!item && drag.state.value.item === item,
	isLanding: (item) => !!item && drag.landing.value === item,
	isPending: (item) => pending.value.some((m) => m.item === item),
	isMovedByKey: (item) => moved.value?.item === item,
	hasMenu: (item) => menu.value?.item === item,
	press,
	gripKeydown,
	gripClick,
	gripBlur,
	hintId,
};
provide(dragScopeKey, context);

// the entry of the menu, of the keyboard or of the pointer may have gone with a new tree
watch(
	order,
	() => {
		const gone = (item?: string) => !!item && !canMoveItem(item);
		if (gone(menu.value?.item)) menu.value = null;
		if (gone(moved.value?.item)) moved.value = null;
		drag.refresh();
	},
	{ flush: 'post' }
);

function canMoveItem(item: string): boolean {
	const found = find(settled.value, item);
	return !!found && canMove(found.entry);
}

onUpdated(() => drag.refresh());
onMounted(() => ConnectionHandler.addConnectionChangeListener(onConnectionChanged));
onBeforeUnmount(() => {
	ConnectionHandler.removeConnectionChangeListener(onConnectionChanged);
	drag.stop();
});
</script>

<template>
	<!-- the scope has no box of its own, so that it does not affect the layout of its content -->
	<div class="contents" data-drag-scope>
		<ui-generic v-if="ui.content" :ui="ui.content" />

		<template v-if="ui.input">
			<DragMenu
				v-if="menu && choices.length"
				:anchor="menu.grip"
				:choices="choices"
				@choose="choose"
				@close="closeMenu"
			/>
			<div :id="hintId" hidden>{{ t('drag.hint') }}</div>
			<div class="announcement" aria-live="assertive" data-drag-announcement>{{ announcement }}</div>
		</template>
	</div>
</template>

<style scoped>
/* only for a screen reader, and without any size, which a scroller around it could reach */
.announcement {
	position: fixed;
	top: 0;
	left: 0;
	width: 1px;
	height: 1px;
	overflow: hidden;
	clip-path: inset(50%);
	white-space: nowrap;
}
</style>
