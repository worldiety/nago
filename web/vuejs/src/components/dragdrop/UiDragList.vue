<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, inject, onBeforeUnmount, useTemplateRef, watch } from 'vue';
import UiGeneric from '@/components/UiGeneric.vue';
import UiDragItem from '@/components/dragdrop/UiDragItem.vue';
import { dragScopeKey, type ListEntry, type ScopeList } from '@/components/dragdrop/dragScope';
import { onDragTouchMove } from '@/components/shared/drag/dragGesture';
import { frameCSS } from '@/components/shared/frame';
import { cssLengthValue } from '@/components/shared/length';
import { type DragList, DragLayoutValues } from '@/shared/proto/nprotoc_gen';

const props = defineProps<{
	ui: DragList;
}>();

const scope = inject(dragScopeKey, null);
const el = useTemplateRef<HTMLElement>('el');

const entries = computed<ListEntry[]>(() =>
	(props.ui.items?.value ?? []).map((ui, i) => ({
		id: ui.id ?? '',
		key: ui.id ? 'id:' + ui.id : 'index:' + i,
		kind: ui.kind ?? '',
		fixed: !!ui.fixed,
		into: !!ui.into,
		accepts: ui.restricted ? (ui.accepts?.value ?? []) : undefined,
		ui,
	}))
);

const LAYOUTS = {
	[DragLayoutValues.DragLayoutColumn]: 'column',
	[DragLayoutValues.DragLayoutRow]: 'row',
	[DragLayoutValues.DragLayoutWrap]: 'wrap',
	[DragLayoutValues.DragLayoutGrid]: 'grid',
} as const;
const layout = computed(() => LAYOUTS[(props.ui.layout ?? 0) as DragLayoutValues] ?? 'column');

const list: ScopeList = {
	get id() {
		return props.ui.id ?? '';
	},
	get label() {
		return props.ui.label ?? '';
	},
	get entries() {
		return entries.value;
	},
	get layout() {
		return layout.value;
	},
	get accepts() {
		return props.ui.restricted ? (props.ui.accepts?.value ?? []) : undefined;
	},
	get el() {
		return el.value;
	},
};

// the next tree may show another list here
let unregister = () => {};
watch(
	() => list.id,
	(id) => {
		unregister();
		unregister = scope && id ? scope.register(list) : () => {};
	},
	{ immediate: true }
);
onBeforeUnmount(() => unregister());

const shown = computed(() => (scope && list.id ? scope.entriesOf(list) : entries.value));
const movable = computed(() => !!scope?.active && shown.value.some((e) => !e.fixed));
const space = computed(() => scope?.space ?? null);
const slot = computed(() => (list.id && space.value?.slot.list === list.id ? space.value.slot : null));
const forbidden = computed(() => !!list.id && scope?.forbidden === list.id);
const message = computed(() => scope?.messageAt(list) ?? '');

const frame = computed(() => frameCSS(props.ui.frame).join(';'));
const columns = computed(() => {
	if (layout.value !== 'grid') return undefined;
	if (props.ui.columns) return `repeat(${props.ui.columns}, minmax(0, 1fr))`;
	return `repeat(auto-fill, minmax(min(${cssLengthValue(props.ui.columnWidth) || '10rem'}, 100%), 1fr))`;
});
const entriesStyle = computed(() => {
	const styles: Record<string, string | undefined> = {
		gap: cssLengthValue(props.ui.gap) || undefined,
		gridTemplateColumns: columns.value,
	};
	// a list, into which an entry comes from another one, grows
	if (slot.value && space.value) {
		const { width, height } = space.value.extra;
		if (height) styles.paddingBottom = height + 'px';
		if (width) styles[slot.value.rtl ? 'paddingLeft' : 'paddingRight'] = width + 'px';
	}
	return styles;
});
const slotStyle = computed(() => {
	if (!slot.value) return undefined;
	const { rtl, start, top, width, height } = slot.value;
	return { [rtl ? 'right' : 'left']: start + 'px', top: top + 'px', width: width + 'px', height: height + 'px' };
});

// without dragging, the list does not slow down the scrolling by a finger
const listeners = computed(() => (movable.value ? { touchmove: onDragTouchMove } : {}));
</script>

<template>
	<div class="drag-list" :style="frame">
		<div
			ref="el"
			class="entries"
			:class="[layout, { dragging: space, forbidden }]"
			:style="entriesStyle"
			role="list"
			:aria-label="ui.label || undefined"
			:data-drag-list="list.id"
			v-on="listeners"
		>
			<UiDragItem
				v-for="entry in shown"
				:key="entry.key"
				:entry="entry"
				:movable="movable"
				:shift="space?.shifts.get(entry.id)"
				:beside="layout !== 'column'"
			/>
			<ui-generic v-if="!shown.length && !slot && ui.empty" :ui="ui.empty" />
			<!-- an entry, which goes into another one, will not stand here -->
			<div
				v-if="slot && !scope?.into"
				class="slot"
				:class="{ dashed: !ui.slot }"
				aria-hidden="true"
				data-drag-slot
				:style="slotStyle"
			>
				<ui-generic v-if="ui.slot" :ui="ui.slot" />
			</div>
		</div>
		<div v-if="message" class="message" role="alert" data-drag-message>{{ message }}</div>
	</div>
</template>

<style scoped>
@reference '@/assets/css/tailwind.css';

.drag-list {
	display: flex;
	flex-direction: column;
	min-width: 0;
}

.entries {
	position: relative;
	display: flex;
	flex: 1 1 auto;
	flex-direction: column;
	/* an empty list can be seen and hit, while the user drags */
	min-height: 2.5rem;
	border-radius: 0.5rem;
}

/* it contains all entries, also if they are wider than the list */
.entries.row {
	flex-direction: row;
	width: max-content;
	min-width: 100%;
}

.entries.wrap {
	flex-flow: row wrap;
	align-items: flex-start;
}

.entries.grid {
	display: grid;
	align-content: start;

	/* see measureArea */
	&.measuring > .drag-item {
		height: auto !important;
	}

	/* the view of an empty list */
	& > :deep(:not(.drag-item, .slot)) {
		grid-column: 1 / -1;
	}
}

.forbidden {
	@apply bg-CBEB outline outline-1 outline-CBET;
}

/* the place, where the dragged entry will stand */
.slot {
	position: absolute;
	display: flex;
	flex-direction: column;
	pointer-events: none;

	/* the view of the application fills it */
	& > :deep(*) {
		flex: 1 1 auto;
	}
}

.dashed {
	border: 2px dashed var(--I0);
	border-radius: 0.5rem;
	@apply bg-I0/10;
}

.message {
	margin-top: 0.5rem;
	border-radius: 0.375rem;
	@apply bg-CBEB px-3 py-2 text-sm text-CBET;
}
</style>
