<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { onBeforeUnmount, onMounted, toRef, useTemplateRef } from 'vue';
import { autoUpdate, flip, offset, shift, useFloating } from '@floating-ui/vue';
import type { Place } from '@/components/dragdrop/dragOrder';

/** DragChoice is a move, which the user can choose instead of dragging. */
export interface DragChoice {
	text: string;
	disabled: boolean;
	place: Place;
}

const props = defineProps<{
	anchor: HTMLElement;
	choices: DragChoice[];
}>();

const emit = defineEmits<{
	choose: [place: Place];
	/** close tells, whether the grip gets the focus back */
	close: [focus: boolean];
}>();

const menu = useTemplateRef<HTMLElement>('menu');
const { floatingStyles } = useFloating(toRef(props, 'anchor'), menu, {
	placement: 'bottom-start',
	strategy: 'fixed',
	whileElementsMounted: autoUpdate,
	middleware: [offset(4), flip(), shift({ padding: 8 })],
});

function items(): HTMLElement[] {
	return [...menu.value!.querySelectorAll<HTMLElement>('button:not(:disabled)')];
}

function onKeydown(e: KeyboardEvent) {
	if (e.key === 'Escape' || e.key === 'Tab') {
		// a dialog around the list stays open
		e.preventDefault();
		e.stopPropagation();
		emit('close', true);
		return;
	}

	const all = items();
	const at = all.indexOf(document.activeElement as HTMLElement);
	const next = {
		ArrowDown: (at + 1) % all.length,
		ArrowUp: (at - 1 + all.length) % all.length,
		Home: 0,
		End: all.length - 1,
	}[e.key];
	if (next === undefined) return;
	e.preventDefault();
	all[next].focus();
}

function onPointerDown(e: PointerEvent) {
	const target = e.target as Node;
	// a press on the grip closes the menu by its click
	if (!menu.value?.contains(target) && !props.anchor.contains(target)) emit('close', false);
}

onMounted(() => {
	// the top layer is above any dialog and is not clipped, an old browser shows the menu by its z-index
	(menu.value as HTMLElement & { showPopover?: () => void }).showPopover?.();
	items()[0]?.focus({ preventScroll: true });
	document.addEventListener('pointerdown', onPointerDown, true);
});
onBeforeUnmount(() => document.removeEventListener('pointerdown', onPointerDown, true));
</script>

<template>
	<div
		ref="menu"
		class="menu"
		popover="manual"
		role="menu"
		:style="floatingStyles"
		data-drag-menu
		@keydown="onKeydown"
		@click.stop
	>
		<button
			v-for="(choice, i) in choices"
			:key="i"
			type="button"
			role="menuitem"
			tabindex="-1"
			:disabled="choice.disabled"
			@click="emit('choose', choice.place)"
		>
			{{ choice.text }}
		</button>
	</div>
</template>

<style scoped>
@reference '@/assets/css/tailwind.css';

/* also resets the styles, which a browser gives to a popover */
.menu {
	right: auto;
	bottom: auto;
	z-index: 1000;
	margin: 0;
	border: 0;
	min-width: 14rem;
	max-width: min(24rem, calc(100vw - 1rem));
	max-height: 60vh;
	overflow-y: auto;
	@apply rounded-xl bg-M2 p-2 text-sm text-M8 shadow-md;

	button {
		display: block;
		width: 100%;
		@apply rounded-lg px-2 py-2 text-start;

		&:hover,
		&:focus-visible {
			@apply bg-I0/15 outline-hidden;
		}

		&:disabled {
			@apply bg-transparent opacity-50;
		}
	}
}
</style>
