<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, inject, onBeforeUnmount, useTemplateRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import UiGeneric from '@/components/UiGeneric.vue';
import { dragItemKey, dragScopeKey } from '@/components/dragdrop/dragScope';
import { randomID } from '@/components/shared/util';
import type { DragHandle } from '@/shared/proto/nprotoc_gen';

const props = defineProps<{
	/** ui is the place of the grip, which the application has chosen, or undefined for the default one */
	ui?: DragHandle;
}>();

const { t } = useI18n();
const scope = inject(dragScopeKey, null);
const item = inject(dragItemKey, null);
const grip = useTemplateRef<HTMLElement>('grip');
const gripId = randomID();

// a grip outside of any entry has no id
const entry = computed(() => (scope?.active && (!props.ui || props.ui.item) ? item?.entry : undefined));

let unregister = () => {};
watch(
	[() => entry.value?.id, grip],
	([id, el]) => {
		unregister();
		unregister = scope && id && el ? scope.registerGrip(id, el) : () => {};
	},
	{ flush: 'post', immediate: true }
);
onBeforeUnmount(() => unregister());

const label = computed(() => entry.value?.ui.label);
</script>

<template>
	<!-- a fixed entry leaves the space of the grip free -->
	<span v-if="entry?.fixed" class="grip invisible" aria-hidden="true">
		<ui-generic v-if="ui?.content" :ui="ui.content" />
	</span>
	<!-- without a label, the content of the entry names it -->
	<button
		v-else-if="entry"
		:id="gripId"
		ref="grip"
		type="button"
		class="grip"
		:aria-label="label ? t('drag.move', { entry: label }) : t('drag.moveEntry')"
		:aria-labelledby="label ? undefined : `${gripId} ${item!.contentId}`"
		:aria-describedby="scope!.hintId"
		aria-haspopup="menu"
		:aria-expanded="scope!.hasMenu(entry.id)"
		data-drag-handle
		@click.stop="scope!.gripClick(entry, grip!)"
		@keydown="scope!.gripKeydown($event, entry)"
		@blur="scope!.gripBlur(entry)"
	>
		<ui-generic v-if="ui?.content" :ui="ui.content" />
		<svg v-else viewBox="0 0 10 16" width="10" height="16" fill="currentColor" aria-hidden="true">
			<circle cx="2" cy="2" r="1.5" />
			<circle cx="8" cy="2" r="1.5" />
			<circle cx="2" cy="8" r="1.5" />
			<circle cx="8" cy="8" r="1.5" />
			<circle cx="2" cy="14" r="1.5" />
			<circle cx="8" cy="14" r="1.5" />
		</svg>
	</button>
</template>

<style scoped>
@reference '@/assets/css/tailwind.css';

.grip {
	display: inline-flex;
	flex: none;
	align-items: center;
	justify-content: center;
	min-width: 1.75rem;
	min-height: 1.75rem;
	border-radius: 0.375rem;
	@apply text-M8/60;
}

button.grip {
	cursor: grab;
	/* a finger drags at once and does not scroll */
	touch-action: none;

	&[aria-expanded='true'] {
		@apply bg-M8/10 text-M8;
	}

	/* a touch device would keep it after the touch */
	@media (hover: hover) {
		&:hover {
			@apply bg-M8/10 text-M8;
		}
	}

	&:focus-visible {
		outline: 2px solid var(--I0);
	}
}

@media (pointer: coarse) {
	.grip {
		min-width: 2.75rem;
		min-height: 2.75rem;
	}
}
</style>
