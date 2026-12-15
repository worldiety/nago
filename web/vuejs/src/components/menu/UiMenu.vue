<!--
 Copyright (c) 2025 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, onMounted, onUpdated, ref } from 'vue';
import UiGeneric from '@/components/UiGeneric.vue';
import { frameCSS } from '@/components/shared/frame';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import { autoUpdate, flip, offset, shift, useFloating } from '@floating-ui/vue';
import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/vue';
import { Menu as ProtoMenu, MenuItem as ProtoMenuItem } from '@/shared/proto/nprotoc_gen';
import { FunctionCallRequested } from '@/shared/proto/nprotoc_gen';
import { pxLengthValue } from '@/components/shared/length';

const props = defineProps<{
	ui: ProtoMenu;
}>();

const serviceAdapter = useServiceAdapter();

const trigger = ref();
const menu = ref();

const anchorIsButton = ref(false);

const { floatingStyles } = useFloating(trigger, menu, {
	placement: 'bottom-start',
	strategy: 'fixed',
	whileElementsMounted: autoUpdate,
	middleware: [flip(), shift({ crossAxis: true }), offset(pxLengthValue(props.ui.offset))],
});

function itemClick(item: ProtoMenuItem) {
	if (item.action) {
		serviceAdapter.sendEvent(new FunctionCallRequested(item.action, nextRID()));
		return;
	}
}

const styles = computed<string>(() => {
	const styles = frameCSS(props.ui.frame);
	return styles.join(';');
});

function checkAnchorType() {
	if (!trigger.value) return;

	const anchor = trigger.value.$el.firstChild;
	if (!anchor) return;

	anchorIsButton.value = anchor.tagName.toLowerCase() === 'button';
}

// Headless UI restores focus to the MenuButton element after closing the menu. If the anchor is a button itself,
// the MenuButton is rendered as a non-interactive div, so we forward the focus to the actual anchor button.
function forwardFocusToAnchor() {
	if (!anchorIsButton.value) return;

	const anchor = trigger.value?.$el?.firstElementChild as HTMLElement | null | undefined;
	anchor?.focus({ preventScroll: true });
}

onMounted(checkAnchorType);
onUpdated(checkAnchorType);
</script>

<template>
	<Menu as="div" class="relative inline-block text-left" :style="styles">
		<div>
			<MenuButton
				ref="trigger"
				class="inline-flex w-full justify-center"
				:as="anchorIsButton ? 'div' : undefined"
				:tabindex="anchorIsButton ? -1 : undefined"
				@click.stop
				@focus="forwardFocusToAnchor"
			>
				<ui-generic v-if="props.ui.anchor" :ui="props.ui.anchor" :tabindex="anchorIsButton ? 0 : undefined" />
			</MenuButton>
		</div>

		<MenuItems
			ref="menu"
			class="z-40 min-w-56 max-h-screen divide-y divide-M3 rounded-xl bg-M2 shadow-md overflow-y-auto"
			:style="floatingStyles"
		>
			<div v-for="section in props.ui.groups?.value" class="p-2">
				<template v-if="section.customContent">
					<UiGeneric :ui="section.customContent" />
				</template>
				<template v-else>
					<MenuItem v-for="itemUi in section.items?.value" v-slot="{ active }" @click.stop>
						<button
							type="button"
							:class="[
								active ? 'bg-I0/15' : '',
								'group flex w-full items-center rounded-lg py-3 px-2 text-sm',
							]"
							:aria-label="itemUi.accessibilityLabel"
							@click="itemClick(itemUi)"
						>
							<ui-generic
								v-if="itemUi.content"
								:ui="itemUi.content"
								:aria-hidden="!!itemUi.accessibilityLabel"
							/>
						</button>
					</MenuItem>
				</template>
			</div>
		</MenuItems>
	</Menu>
</template>
