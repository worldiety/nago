<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, inject, onBeforeUnmount, onMounted, onUpdated, ref, watch } from 'vue';
import HideIcon from '@/assets/svg/hide.svg';
import RevealIcon from '@/assets/svg/reveal.svg';
import InputWrapper from '@/components/shared/InputWrapper.vue';
import { frameCSS } from '@/components/shared/frame';
import { inputWrapperStyleFrom } from '@/components/shared/inputWrapperStyle';
import { TextFieldSync } from '@/components/shared/textFieldSync';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID, renderedRID } from '@/eventhandling';
import { PasswordField, UpdateStateValueRequested } from '@/shared/proto/nprotoc_gen';
import { PRE_SUBMIT_GROUP, PreSubmitGroup } from '@/components/form/preSubmitGroup';
import { randomID } from '@/components/shared/util';

const props = defineProps<{
	ui: PasswordField;
}>();

const fallbackId = randomID();
const id = computed<string>(() => props.ui.id || fallbackId);

const serviceAdapter = useServiceAdapter();

const preSubmitGroup = inject<PreSubmitGroup | null>(PRE_SUBMIT_GROUP, null);

const revealed = ref(props.ui.revealed);
const passwordInput = ref<HTMLElement | undefined>();
const inputValue = ref<string>(props.ui.value ?? '');
let timer: number = 0;
// unmounting tells a focusout caused by our own removal apart from the user really leaving the field.
let unmounting = false;
// sync decides, whether a server rendering replaces the input or the text typed by the user wins, see TextFieldSync.
const sync = new TextFieldSync(inputValue.value, props.ui.inputValue);

const frameStyles = computed<string>(() => {
	return frameCSS(props.ui.frame).join(';');
});

/**
 * Adopts values coming from the server, unless the user has typed something, which the server does not know yet, or the
 * rendering may have been made before the server received what we have sent last, see TextFieldSync and UiTextField.
 * The protocol does not transmit an empty value, which thus arrives as undefined.
 *
 * A stack reuses this instance for whichever field moves to its place. It then starts like a new one, and text which
 * has not been transmitted yet is dropped like the text of a removed field.
 */
watch(
	() => props.ui,
	(newValue) => {
		const serverValue = newValue.value ?? '';
		if (
			!sync.rebind(newValue.inputValue, serverValue) &&
			!sync.adopt(inputValue.value, serverValue, renderedRID())
		) {
			return;
		}

		clearTimeout(timer);
		inputValue.value = serverValue;
	}
);

function submitInputValue(force: boolean): void {
	// Removing the focused input makes the browser emit a focusout. Sending then would write the password back into a
	// state, which the server has just emptied, e.g. after a login.
	if (unmounting) {
		return;
	}

	// Any pending debounce is obsolete from here on: either we send right now ourselves, or the server already has
	// or is about to have the value. Would it fire later, the server would take the same value for another input.
	clearTimeout(timer);

	// Compared with what has been sent and not with props.ui.value, which still lags behind while a transmitted
	// value is on its way.
	if (!sync.hasUnsentInput(inputValue.value)) {
		return;
	}

	// Note, that the sendEvent may have a huge latency, causing ghost updates for the user input.
	// Thus, immediately increase the request id, so that everybody knows, that any older responses are outdated.
	nextRID();

	if (force || props.ui.debounce?.disabled) {
		sendInputValue();
		return;
	}

	debouncedInput();
}

function sendInputValue(functionPointer: number = 0): void {
	const rid = nextRID();
	serviceAdapter.sendEvent(
		new UpdateStateValueRequested(props.ui.inputValue, functionPointer, rid, inputValue.value)
	);
	sync.sent(inputValue.value, rid);
}

function deserializeGoDuration(durationInNanoseconds: number): number {
	return durationInNanoseconds / 1e6;
}

function debouncedInput() {
	let debounceTime = 500; // ms
	const configuredTime = props.ui.debounce?.time;
	if (configuredTime && configuredTime > 0) {
		debounceTime = deserializeGoDuration(configuredTime);
	}

	clearTimeout(timer);
	timer = window.setTimeout(() => {
		if (sync.hasUnsentInput(inputValue.value)) sendInputValue();
	}, debounceTime);
}

function handleKeydownEnter(event: Event) {
	if (!props.ui.keydownEnter) return;

	event.stopPropagation();
	// Like the text field, the enter carries the typed value, so that the callback sees it, even if the debounce has
	// not sent it yet. The server calls the callback also without a state.
	clearTimeout(timer); // cancel any debounced follow up event
	sendInputValue(props.ui.keydownEnter);
}

function toggleRevealed(): void {
	revealed.value = !revealed.value;
	passwordInput.value?.focus();
}

watch(
	() => props.ui.revealed,
	() => (revealed.value = props.ui.revealed)
);

onBeforeUnmount(() => {
	unmounting = true;
	clearTimeout(timer);
	sync.handOver(inputValue.value);
});

// takeOverInput goes on with the unsent text of the field, which this rendering has moved here, see UiTextField.
function takeOverInput(): void {
	const input = sync.takeOver();
	if (input === undefined) {
		return;
	}

	inputValue.value = input;
	submitInputValue(false);
}

onUpdated(takeOverInput);

onMounted(() => {
	if (preSubmitGroup) preSubmitGroup.join(() => submitInputValue(true));
	takeOverInput();
});
</script>

<template>
	<div v-if="!ui.invisible" :style="frameStyles">
		<InputWrapper
			:wrapper-style="inputWrapperStyleFrom(props.ui.style)"
			:label="props.ui.label"
			:error="props.ui.errorText"
			:help="props.ui.supportingText"
			:disabled="props.ui.disabled"
			:input-id="id"
		>
			<div class="relative hover:text-primary focus-within:text-primary">
				<input
					:id="id"
					ref="passwordInput"
					v-model="inputValue"
					:autocomplete="props.ui.disableAutocomplete ? 'off' : ui.autocomplete"
					class="input-field !pr-10"
					:disabled="props.ui.disabled"
					:type="revealed ? 'text' : 'password'"
					:aria-description="ui.errorText || ui.supportingText"
					:aria-invalid="!!ui.errorText"
					@keydown.enter="handleKeydownEnter"
					@focusout="submitInputValue(true)"
					@input="submitInputValue(false)"
				/>
				<div class="additional-right">
					<button
						type="button"
						class="button-tertiary square small reveal-button"
						:disabled="ui.disabled"
						:aria-label="revealed ? $t('passwordField.hidePassword') : $t('passwordField.showPassword')"
						@click="toggleRevealed"
						@keydown.enter="toggleRevealed"
					>
						<RevealIcon v-if="!revealed" class="w-6" />
						<HideIcon v-else class="w-6" />
					</button>
				</div>
			</div>
		</InputWrapper>
	</div>
</template>

<style scoped>
@reference '@/assets/css/tailwind.css';
.additional-left,
.additional-right {
	@apply absolute top-1/2 -translate-y-1/2 pointer-events-auto;
}

.additional-left {
	@apply left-1.5;
}

.additional-right {
	@apply right-1.5;
}

.reveal-button {
	@apply size-8 p-1;
}
</style>
