<!--
 Copyright (c) 2025 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, useTemplateRef } from 'vue';
import UiGeneric from '@/components/UiGeneric.vue';
import { type DnDArea as Area, dropTargetArea, pressArea, registerArea } from '@/components/dnd/dndAreas';
import { onDragTouchMove } from '@/components/shared/drag/dragGesture';
import { frameCSS } from '@/components/shared/frame';
import { randomID } from '@/components/shared/util';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import type { DnDArea } from '@/shared/proto/nprotoc_gen';
import { UpdateStateValueRequested } from '@/shared/proto/nprotoc_gen';

const props = defineProps<{
	ui: DnDArea;
}>();

const fallbackId = randomID();
const id = computed(() => props.ui.id || fallbackId);

const serviceAdapter = useServiceAdapter();
const root = useTemplateRef<HTMLElement>('root');

const styles = computed<string>(() => {
	const styles = frameCSS(props.ui.frame);
	return styles.join(';');
});

const area: Area = {
	get id() {
		return id.value;
	},
	get canDrag() {
		return !!props.ui.dnD?.canDrag;
	},
	get canDrop() {
		return !!props.ui.dnD?.canDrop;
	},
	get accepts() {
		return props.ui.dnD?.droppableIDs?.value;
	},
	drop: (dragId) => serviceAdapter.sendEvent(new UpdateStateValueRequested(props.ui.droppedId, 0, nextRID(), dragId)),
};

// over tells, that a drag is above this area, and whether it accepts the drop
const over = computed(() => (dropTargetArea.value?.area === area ? dropTargetArea.value : null));

// without dragging, the area does not slow down the scrolling by a finger
const listeners = computed(() =>
	props.ui.dnD?.canDrag
		? {
				pointerdown: (e: PointerEvent) => pressArea(e, root.value!, area),
				touchmove: onDragTouchMove,
			}
		: {}
);

let unregister = () => {};
onMounted(() => (unregister = registerArea(root.value!, area)));
onBeforeUnmount(() => unregister());
</script>

<template>
	<!-- dnd area -->
	<div
		:id="id"
		ref="root"
		:class="{
			'outline-solid outline-1 -outline-offset-1': over,
			'outline-green-500 bg-green-50': over?.allowed,
			'outline-red-600 bg-red-50': over && !over.allowed,
		}"
		:style="styles"
		:data-draggable="ui.dnD?.canDrag ? '' : undefined"
		v-on="listeners"
	>
		<ui-generic v-for="childUi in props.ui.children?.value" :ui="childUi" />
	</div>
</template>
