<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, inject, onBeforeUnmount, onMounted, provide, useTemplateRef } from 'vue';
import UiGeneric from '@/components/UiGeneric.vue';
import UiDragHandle from '@/components/dragdrop/UiDragHandle.vue';
import { dragItemKey, dragScopeKey, type ListEntry } from '@/components/dragdrop/dragScope';
import { randomID } from '@/components/shared/util';

const props = defineProps<{
	entry: ListEntry;
	/** movable tells, that the list has entries with a grip, so that also a fixed one leaves space for it */
	movable: boolean;
	/** shift is, how far the entry gives way for the dragged one */
	shift?: number;
}>();

const scope = inject(dragScopeKey, null);
const el = useTemplateRef<HTMLElement>('el');
const contentId = randomID();

provide(dragItemKey, {
	get entry() {
		return props.entry;
	},
	contentId,
});

// the component belongs to the same id forever, because that is its key
let unregister = () => {};
onMounted(() => {
	if (scope && props.entry.id) unregister = scope.registerItem(props.entry.id, el.value!);
});
onBeforeUnmount(() => unregister());

const draggable = computed(() => props.movable && !props.entry.fixed);
const listeners = computed(() =>
	draggable.value ? { pointerdown: (e: PointerEvent) => scope?.press(e, props.entry, el.value!) } : {}
);

const classes = computed(() => {
	const id = props.entry.id;
	if (!scope || !id) return {};
	return {
		dragged: scope.isDragged(id),
		landing: scope.isLanding(id),
		pending: scope.isPending(id),
		moved: scope.isMovedByKey(id),
	};
});
</script>

<template>
	<div
		ref="el"
		class="drag-item"
		:class="classes"
		:style="shift ? { transform: `translateY(${shift}px)` } : undefined"
		role="listitem"
		:aria-busy="classes.pending || undefined"
		:data-drag-item="entry.id"
		:data-draggable="draggable ? '' : undefined"
		v-on="listeners"
	>
		<UiDragHandle v-if="movable && !entry.ui.ownHandle" />
		<div :id="contentId" class="content">
			<ui-generic v-if="entry.ui.content" :ui="entry.ui.content" />
		</div>
	</div>
</template>

<style scoped>
.drag-item {
	display: flex;
	align-items: center;
	gap: 0.25rem;
	min-width: 0;
	border-radius: 0.5rem;
}

/* the content gets the width of the list */
.content {
	display: flex;
	flex: 1 1 0;
	flex-direction: column;
	min-width: 0;
}

/* only during the drag, so that the entries stay, where they are, when it ends */
.dragging > .drag-item {
	transition: transform 160ms ease-out;
}

/* the preview shows the entry instead */
.dragged {
	opacity: 0;
}

.landing {
	visibility: hidden;
}

/* the place is not confirmed yet, by the user or by the server */
.moved {
	outline: 2px solid var(--I0);
	outline-offset: 2px;
}

/* on a fast connection, nothing of it is seen */
.pending {
	animation: drag-pending 700ms ease-in-out 300ms infinite alternate;
}

@keyframes drag-pending {
	to {
		opacity: 0.5;
	}
}

@media (prefers-reduced-motion: reduce) {
	.dragging > .drag-item {
		transition: none;
	}

	.pending {
		animation: none;
		opacity: 0.6;
	}
}
</style>
