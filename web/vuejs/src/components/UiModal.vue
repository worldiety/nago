<!--
 Copyright (c) 2025 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<template>
	<div v-if="!ui.content"></div>
	<Teleport v-else-if="ui.modalType == ModalTypeValues.ModalTypeNotifications" to="#ora-notifications">
		<Transition>
			<div
				v-show="ui.content"
				class="pointer-events-none fixed max-w-full"
				:style="styles"
				:data-ora-capture-exclude="captureExcludeAttribute"
			>
				<UiGeneric :ui="ui.content" class="" />
			</div>
		</Transition>
	</Teleport>

	<Teleport v-else-if="ui.modalType == ModalTypeValues.ModalTypeOverlay" to="#ora-overlay">
		<Transition>
			<div
				v-show="ui.content"
				class="pointer-events-auto fixed"
				:style="styles"
				:data-ora-capture-exclude="captureExcludeAttribute"
				@click.stop="sendDismissEvent"
			>
				<UiGeneric :ui="ui.content" class="" />
			</div>
		</Transition>
	</Teleport>

	<Teleport v-else-if="ui.modalType == ModalTypeValues.ModalTypeDock" :to="DOCK_CONTAINER_SELECTOR">
		<!-- a dock is a column at the right edge, which stays operable while a dialog is open, see dock.ts -->
		<div class="pointer-events-auto h-full shrink-0 overflow-y-auto" :style="`width: ${dockWidth}`">
			<UiGeneric :ui="ui.content" class="" />
		</div>
	</Teleport>

	<Teleport v-else to="#ora-modals">
		<!-- with a dock, the dialog takes only the room left of it and scrolls within it, if it would be wider -->
		<div
			ref="dialogContainer"
			class="pointer-events-auto fixed"
			:class="{ 'ora-docked-dialog': dockActive }"
			:data-ora-capture-exclude="captureExcludeAttribute"
			@pointerdown="pressedOnBackdrop = $event.target === $event.currentTarget"
			@pointerup="releasedOnBackdrop = $event.target === $event.currentTarget"
			@click.stop="onBackdropClick"
		>
			<UiGeneric
				v-if="ui.content"
				:ui="ui.content"
				:class="dockActive ? 'h-full w-full' : 'h-screen w-screen'"
				@click.stop
			/>
		</div>
	</Teleport>
</template>

<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, onUnmounted, ref, watch } from 'vue';
import UiGeneric from '@/components/UiGeneric.vue';
import { DOCK_CONTAINER_SELECTOR, dockColumnWidth } from '@/components/shared/dock';
import { dockActive, docks } from '@/components/shared/dockState';
import { cssLengthValue } from '@/components/shared/length';
import { ModalManager } from '@/components/shared/modalManager';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import type { Modal } from '@/shared/proto/nprotoc_gen';
import { FunctionCallRequested } from '@/shared/proto/nprotoc_gen';
import { ModalTypeValues } from '@/shared/proto/nprotoc_gen';

const props = defineProps<{
	ui: Modal;
}>();

const serviceAdapter = useServiceAdapter();
const dialogContainer = ref<HTMLElement | undefined>();

const isDock = computed<boolean>(() => props.ui.modalType == ModalTypeValues.ModalTypeDock);

// the attribute data-ora-capture-exclude (CAPTURE_EXCLUDE_ATTRIBUTE of dock.ts) marks the content for screenshot.ts,
// an undefined value does not render the attribute at all
const captureExcludeAttribute = computed<string | undefined>(() => (props.ui.captureExcluded ? '' : undefined));

const dockWidth = computed<string>(() => dockColumnWidth(props.ui.width ? cssLengthValue(props.ui.width) : undefined));

// the handle of this dock within the registry, which only exists, while the dock shows content
let dockHandle: number | undefined;

function updateDock(): void {
	const mounted = isDock.value && !!props.ui.content;
	if (!mounted) {
		if (dockHandle !== undefined) docks.remove(dockHandle);
		dockHandle = undefined;
		return;
	}

	const width = props.ui.width ? cssLengthValue(props.ui.width) : undefined;
	if (dockHandle === undefined) {
		dockHandle = docks.add(width);
	} else {
		docks.update(dockHandle, width);
	}
}

watch(() => [isDock.value, !!props.ui.content, props.ui.width], updateDock);

const styles = computed<string>(() => {
	const styles: string[] = [];
	if (props.ui.right) {
		styles.push(`right: ${cssLengthValue(props.ui.right)}`);
	}

	if (props.ui.top) {
		styles.push(`top: ${cssLengthValue(props.ui.top)}`);
	}

	if (props.ui.left) {
		styles.push(`left: ${cssLengthValue(props.ui.left)}`);
	}

	if (props.ui.bottom) {
		styles.push(`bottom: ${cssLengthValue(props.ui.bottom)}`);
	}

	return styles.join(';');
});

function sendDismissEvent() {
	if (!props.ui.onDismissRequest) return;

	serviceAdapter.sendEvent(new FunctionCallRequested(props.ui.onDismissRequest, nextRID()));
}

// Chrome and Safari send a click to the common ancestor, if the button is pressed inside the dialog, e.g. to
// select text, and released outside of it, or the other way round. That ancestor is the backdrop, so only a click
// which starts and ends on the backdrop dismisses.
let pressedOnBackdrop = false;
let releasedOnBackdrop = false;

function onBackdropClick(e: MouseEvent) {
	const onBackdrop = pressedOnBackdrop && releasedOnBackdrop && e.target === e.currentTarget;
	pressedOnBackdrop = false;
	releasedOnBackdrop = false;
	if (onBackdrop) sendDismissEvent();
}

// returns the dialog element. It is evaluated on each use, because the dialog content may change while it is open.
function getDialog(): HTMLElement | undefined {
	return dialogContainer.value?.querySelector('dialog') ?? undefined;
}

function captureFocusInDialog(): void {
	const dialog = getDialog();
	if (dialog) ModalManager.focusDialogStart(dialog);
}

function onKeydown(e: KeyboardEvent) {
	if (e.code !== 'Escape') return;

	// a dock is closed by the application only, and a key press within a dock dismisses nothing
	if (isDock.value) return;
	if (e.target instanceof Element && isDockElement(e.target)) return;

	// each open modal listens, but only the topmost one is dismissed
	const container = dialogContainer.value;
	if (container ? !ModalManager.isTopmostDialog(container) : !ModalManager.isTopmostOverlay(overlay)) return;

	sendDismissEvent();
}

// overlays and notifications are no dialogs, but escape dismisses only the topmost one of them as well
const overlay = Symbol('overlay');
const dismissableOverlay = computed<boolean>(
	() =>
		(props.ui.modalType == ModalTypeValues.ModalTypeOverlay ||
			props.ui.modalType == ModalTypeValues.ModalTypeNotifications) &&
		!!props.ui.content &&
		!!props.ui.onDismissRequest
);

function updateOverlay(): void {
	if (dismissableOverlay.value) {
		ModalManager.pushOverlay(overlay);
	} else {
		ModalManager.removeOverlay(overlay);
	}
}

watch(dismissableOverlay, updateOverlay);

// tells, whether the element is within a dock
function isDockElement(el: Element): boolean {
	return el.closest(DOCK_CONTAINER_SELECTOR) !== null;
}

// the dialog container only exists, if this is a dialog with content. While it exists, the focus is trapped in it.
// Once it is gone, the ModalManager returns the focus to the element which had it before the dialog has been opened.
watch(dialogContainer, (newContainer, oldContainer) => {
	// a replaced container keeps the opener of the previous one and must not return the focus yet
	const opener = oldContainer ? ModalManager.popDialog(oldContainer, !newContainer) : undefined;

	if (newContainer) {
		ModalManager.pushDialog(newContainer, opener);
		setTimeout(captureFocusInDialog, 100); // wait for dialog content to be rendered
	}
});

let scrollLocked = false;

function setScrollLock(lock: boolean) {
	if (lock === scrollLocked) return;

	scrollLocked = lock;
	if (lock) {
		ModalManager.onModalOpen();
	} else {
		ModalManager.onModalClose();
	}
}

// a dock never locks the scrolling of the page
const locksScrolling = computed<boolean>(
	() => !!props.ui.content && !props.ui.allowBackgroundScrolling && !isDock.value
);

watch(locksScrolling, (lock) => setScrollLock(lock));

onMounted(() => {
	addEventListener('keydown', onKeydown);
	setScrollLock(locksScrolling.value);
	updateDock();
	updateOverlay();
});

onBeforeUnmount(() => {
	setScrollLock(false);
	if (dialogContainer.value) ModalManager.popDialog(dialogContainer.value);
	if (dockHandle !== undefined) docks.remove(dockHandle);
	dockHandle = undefined;
	ModalManager.removeOverlay(overlay);
});

onUnmounted(() => {
	removeEventListener('keydown', onKeydown);
});
</script>
<style>
/* with a dock, #ora-modals keeps its width free and is the containing block of the dialog (App.vue), which fills it */
.ora-docked-dialog {
	inset: 0;
	overflow: auto;
}

/* a dialog, which would be wider than the room left of the dock, is shrunk to it and scrolls within it */
.ora-docked-dialog dialog {
	min-width: 0 !important;
	overflow: auto;
}

.v-enter-active,
.v-leave-active {
	transition: opacity 0.5s ease;
}

.v-enter-from,
.v-leave-to {
	opacity: 0;
}
</style>
