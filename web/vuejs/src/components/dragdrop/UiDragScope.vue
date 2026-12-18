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
} from '@/components/dragdrop/dragOrder';
import { type DragScopeContext, dragScopeKey, type ListEntry, type ScopeList } from '@/components/dragdrop/dragScope';
import { type CancelReason, ListDrag } from '@/components/dragdrop/listDrag';
import { keepsPointer } from '@/components/shared/drag/dragRules';
import { randomID } from '@/components/shared/util';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import ConnectionHandler from '@/shared/network/connectionHandler';
import type { ConnectionState } from '@/shared/network/connectionState';
import { type DragScope, UpdateStateValueRequested } from '@/shared/proto/nprotoc_gen';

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
	return [...registered.values()]
		.filter((l) => l.el)
		.sort((a, b) => (a.el!.compareDocumentPosition(b.el!) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1));
}

// --- order: the tree of the server and on top of it the moves, which it has not acknowledged yet ---

const pending = shallowRef<(Move & { seq: number })[]>([]);
// moved is the place, to which the user moved an entry by the keyboard and which is not confirmed yet
const moved = shallowRef<Move | null>(null);

const settled = computed(() => orderOf(registered.values(), pending.value));
const order = computed<Order<ListEntry>>(() =>
	moved.value ? orderOf(registered.values(), [...pending.value, moved.value]) : settled.value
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
	announcePosition(item);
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

function entryLabel(entry: ListEntry): string {
	const text = entry.ui.label || itemElements.get(entry.id)?.textContent?.replace(/\s+/g, ' ').trim();
	if (!text) return t('drag.entry');
	return text.length > 80 ? text.slice(0, 80) + '…' : text;
}

function listLabel(list: ScopeList): string {
	return list.label || t('drag.list', { n: mounted().indexOf(list) + 1 });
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
		announcePosition(entry.id);
		focusGrip(entry.id);
		return;
	}

	const move = moved.value;
	if (move?.item !== entry.id) return;
	if (e.key === 'Enter' || e.key === ' ') {
		e.preventDefault();
		moved.value = null;
		commit(move.item, move);
		focusGrip(entry.id);
	} else if (e.key === 'Escape') {
		// a dialog around the list stays open
		e.preventDefault();
		e.stopPropagation();
		moved.value = null;
		announce(t('drag.canceled'));
		focusGrip(entry.id);
	}
}

/** nextPlace returns the place of the entry after an arrow key: up or down in its list or in the next list beside. */
function nextPlace(item: string, key: string): Place | null {
	const found = find(order.value, item);
	if (!found) return null;

	if (key === 'ArrowUp' || key === 'ArrowDown') {
		const index = found.index + (key === 'ArrowUp' ? -1 : 1);
		if (index < 0 || index >= found.entries.length) return null;
		return { to: found.list, before: beforeAt(found.entries, item, index) };
	}

	const lists = mounted();
	const at = lists.findIndex((l) => l.id === found.list);
	const rtl = getComputedStyle(lists[at].el!).direction === 'rtl';
	const beside = (key === 'ArrowRight') !== rtl ? lists.slice(at + 1) : lists.slice(0, at).reverse();
	const list = beside.find((l) => canEnter(l, found));
	return list ? { to: list.id, before: beforeAt(order.value.get(list.id)!, item, found.index) } : null;
}

/** canEnter tells, whether the entry can be moved into the list, which must not be within the entry. */
function canEnter(list: ScopeList, found: Found<ListEntry>): boolean {
	// the place by the keyboard is a preview, so the list, in which the entry really is, counts
	const origin = find(settled.value, found.entry.id) ?? found;
	return accepts(list, origin) && !itemElements.get(found.entry.id)?.contains(list.el);
}

// focusing tells, that the grip loses the focus only, because its entry moves within the page
let focusing = false;

async function focusGrip(item: string) {
	focusing = true;
	await nextTick();
	grips.get(item)?.focus();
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
	const choices = [
		{ text: t('drag.up'), disabled: index === 0, place: to(index - 1) },
		{ text: t('drag.down'), disabled: index === last, place: to(index + 1) },
		{ text: t('drag.first'), disabled: index === 0, place: to(0) },
		{ text: t('drag.last'), disabled: index === last, place: { to: list, before: '' } },
	];
	for (const l of mounted()) {
		if (l.id === list || itemElements.get(entry.id)?.contains(l.el)) continue;
		choices.push({
			text: t('drag.toList', { list: listLabel(l) }),
			disabled: !accepts(l, found),
			place: { to: l.id, before: '' },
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
	focusGrip(item);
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
