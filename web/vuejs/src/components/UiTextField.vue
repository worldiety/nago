<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, inject, nextTick, onBeforeUnmount, onMounted, onUpdated, ref, watch } from 'vue';
import CloseIcon from '@/assets/svg/close.svg';
import UiGeneric from '@/components/UiGeneric.vue';
import InputWrapper from '@/components/shared/InputWrapper.vue';
import { frameCSS } from '@/components/shared/frame';
import { inputWrapperStyleFrom } from '@/components/shared/inputWrapperStyle';
import { TextFieldSync } from '@/components/shared/textFieldSync';
import { randomID } from '@/components/shared/util';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID, renderedRID } from '@/eventhandling';
import type { TextField } from '@/shared/proto/nprotoc_gen';
import {
	KeyboardTypeValues,
	TextAlignmentValues,
	TextFieldStyleValues,
	UpdateStateValueRequested,
} from '@/shared/proto/nprotoc_gen';
import { PRE_SUBMIT_GROUP, PreSubmitGroup } from '@/components/form/preSubmitGroup';

const props = defineProps<{
	ui: TextField;
}>();

// All properties may change, because a stack reuses this instance for whichever field moves to its place.
const fallbackId = randomID();
const id = computed<string>(() => props.ui.id || fallbackId);

const serviceAdapter = useServiceAdapter();

const preSubmitGroup = inject<PreSubmitGroup | null>(PRE_SUBMIT_GROUP, null);

const leadingElement = ref<HTMLDivElement>();
const trailingElement = ref<HTMLDivElement>();
const clearButton = ref<HTMLButtonElement>();
const leadingWidth = ref(0);
const trailingWidth = ref(0);

const showZero = computed<boolean>(() => !!props.ui.numberOptions?.showZero);
const step = computed<number>(() => props.ui.numberOptions?.step || 0);
const inputValue = ref<string>(initialInput());
let timer: number = 0;
// unmounting tells a focusout caused by our own destruction apart from the user really leaving the field.
// See onFocusOut for why this matters.
let unmounting = false;
// sync decides, whether a server rendering replaces the input or the text typed by the user wins, see TextFieldSync.
const sync = new TextFieldSync(parseValue(inputValue.value), props.ui.inputValue);

const input = ref<HTMLInputElement>();
const textarea = ref<HTMLTextAreaElement>();
const textareaHeight = ref('auto');

const frameStyles = computed<string>(() => {
	const styles = frameCSS(props.ui.frame);

	return styles.join(';');
});

const inputMode = computed<'numeric' | 'decimal' | 'email' | 'tel' | 'url' | 'search' | 'text' | 'none' | undefined>(
	() => {
		switch (props.ui.keyboardOptions?.keyboardType) {
			case KeyboardTypeValues.KeyboardInteger:
				return 'numeric';
			case KeyboardTypeValues.KeyboardFloat:
				return 'decimal';
			case KeyboardTypeValues.KeyboardEMail:
				return 'email';
			case KeyboardTypeValues.KeyboardPhone:
				return 'tel';
			case KeyboardTypeValues.KeyboardURL:
				return 'url';
			case KeyboardTypeValues.KeyboardSearch:
				return 'search';
		}

		return 'text';
	}
);

const clearButtonVisible = computed<boolean>(() => {
	return (
		!!inputValue.value &&
		!props.ui.disabled &&
		!props.ui.lines &&
		props.ui.style != TextFieldStyleValues.TextFieldBasic &&
		!!props.ui.clearButton
	);
});

function parseFloat(input: string) {
	if (input === '') {
		return '';
	}

	const negative = input.startsWith('-');

	// Remove any non digits, superfluous separators and leading zeros
	const parts = input.split(/[,.]/);
	for (let i = 0; i < parts.length; i++) {
		parts[i] = parts[i].replaceAll(/\D/g, '');
	}
	const lastPart = parts.length > 1 ? parts.pop() : undefined;
	const firstPart = parts.join('');

	// Combine to final value
	let finalValue = firstPart === '' ? '0' : firstPart;
	finalValue += lastPart === undefined || lastPart === '' ? '' : '.' + lastPart;

	finalValue = negative ? '-' + finalValue : finalValue;
	return finalValue;
}

function formatFloat(input: string) {
	const negative = input.indexOf('-') >= 0 && input.indexOf('-') === input.lastIndexOf('-');
	const fractionSeparator = isLanguageGerman() ? ',' : '.';

	const parts = input.split(/[,.]/);
	const decimals = parts.length > 1 ? parts.pop()?.replaceAll(/\D/g, '') : undefined;
	let finalValue = parts.join('').replaceAll(/\D/g, '');
	finalValue = /^0+$/g.test(finalValue) ? '0' : finalValue;

	if (decimals === '' && !showZero.value) {
		finalValue += fractionSeparator; // There is a tailing separator symbol
	} else if (decimals && decimals.length > 0) {
		finalValue += fractionSeparator + decimals;
	}

	if (finalValue === '') {
		finalValue = showZero.value ? '0' : '';
	} else {
		finalValue = negative ? '-' + finalValue : finalValue;
	}
	return finalValue;
}

function parseInt(input: string) {
	const negative = input.lastIndexOf('-') >= 0;
	let value = input.replace(/\D/g, '');
	if (value === '') {
		value = '0';
	} else {
		value = negative ? '-' + value : value;
	}
	return value;
}

function formatInt(input: string) {
	const negative = input.lastIndexOf('-') >= 0;
	const digits = input.split('');

	let finalValue = '';
	for (let i = 0; i < digits.length; i++) {
		const digit = digits[i];
		if (/\D/g.test(digit)) {
			continue;
		}
		if (finalValue !== '' || digit !== '0') {
			finalValue += digit;
		}
	}
	if (finalValue === '') {
		finalValue = showZero.value ? '0' : '';
	} else {
		finalValue = negative ? '-' + finalValue : finalValue;
	}

	return finalValue;
}

function initialInput(): string {
	return props.ui.value ? formatValue(props.ui.value) : '';
}

function parseValue(value: string) {
	switch (props.ui.keyboardOptions?.keyboardType) {
		case KeyboardTypeValues.KeyboardInteger:
			return parseInt(value);
		case KeyboardTypeValues.KeyboardFloat:
			return parseFloat(value);
		default:
			return value;
	}
}

function formatValue(value: string) {
	let formattedValue;
	switch (props.ui.keyboardOptions?.keyboardType) {
		case KeyboardTypeValues.KeyboardInteger:
			formattedValue = formatInt(value);
			break;
		case KeyboardTypeValues.KeyboardFloat:
			formattedValue = formatFloat(value);
			break;
		default:
			formattedValue = value;
	}
	return formattedValue;
}

const inputStyle = computed<string>(() => {
	const styles: string[] = [];

	switch (props.ui.textAlignment) {
		case TextAlignmentValues.TextAlignStart:
			styles.push('text-align: start');
			break;
		case TextAlignmentValues.TextAlignEnd:
			styles.push('text-align: end');
			break;
		case TextAlignmentValues.TextAlignCenter:
			styles.push('text-align: center');
			break;
		case TextAlignmentValues.TextAlignJustify:
			styles.push('text-align: justify', 'text-justify: inter-character'); // inter-character just looks so much better
			break;
	}

	if (props.ui.sizeByContent) {
		styles.push('field-sizing: content');
	}

	if (props.ui.style == TextFieldStyleValues.TextFieldBasic) {
		styles.push('display:inline', 'background:unset');

		return styles.join(';');
	}

	const paddingLeft = leadingWidth.value ? `calc(${leadingWidth.value}px + 0.5rem)` : props.ui.padding?.left;
	const paddingRight = trailingWidth.value
		? `calc(${trailingWidth.value}px + 0.5rem)`
		: clearButtonVisible.value
			? '2.5rem'
			: props.ui.padding?.right;
	const paddingTop = props.ui.padding?.top;
	const paddingBottom = props.ui.padding?.bottom;
	styles.push(
		'padding-left:' + paddingLeft,
		'padding-right:' + paddingRight,
		'padding-top:' + paddingTop,
		'padding-bottom:' + paddingBottom
	);

	if (props.ui.lines) {
		styles.push(`height: ${textareaHeight.value}`);
	}

	if (props.ui.readOnly) {
		styles.push('cursor: default');
	}

	return styles.join(';');
});

function handleKeydownEnter(event: KeyboardEvent) {
	event.stopPropagation();

	// textarea
	if (props.ui.lines) {
		if (!props.ui.keydownEnter || event.shiftKey) return;
		event.preventDefault();
	}

	sendKeydownEnterEvent();
}

function onInputUp() {
	if (isNumerical()) changeValue(step.value);
}

function onInputDown() {
	if (isNumerical()) changeValue(-step.value);
}

function resizeTextarea() {
	if (!textarea.value) return;

	const computedStyle = getComputedStyle(textarea.value);
	const borderTop = window.parseFloat(parseFloat(computedStyle.getPropertyValue('border-top-width')));
	const borderBottom = window.parseFloat(parseFloat(computedStyle.getPropertyValue('border-bottom-width')));
	textarea.value.style.height = 'auto';
	const height = textarea.value.scrollHeight + borderTop + borderBottom;
	textarea.value.style.height = `${height}px`;
	textareaHeight.value = `${height}px`;
}

function sendKeydownEnterEvent() {
	if (!props.ui.keydownEnter) return;

	const parsedValue = parseValue(inputValue.value);
	// note that we must always issue the key-down event, even we did not change the text
	const rid = nextRID();
	serviceAdapter.sendEvent(
		new UpdateStateValueRequested(props.ui.inputValue, props.ui.keydownEnter, rid, parsedValue)
	);
	sync.sent(parsedValue, rid);
	clearTimeout(timer); // cancel any debounced follow up event
}

function onTextareaInput(force: boolean) {
	resizeTextarea();
	submitInputValue(force);
}

function submitInputValue(force: boolean, functionPointer: number = 0): void {
	// a removed field never sends, neither by its focusout, see onFocusOut, nor by the submit of its form
	if (unmounting) {
		return;
	}

	putValueInRange();

	// Any pending debounce is obsolete from here on: either we send right now ourselves, or the server already has
	// or is about to have the value. Would it fire later, it would push back a value the server has meanwhile
	// discarded.
	clearTimeout(timer);

	const parsedValue = parseValue(inputValue.value);
	// Compared with what has been sent and not with props.ui.value, which still lags behind while a transmitted
	// value is on its way: deleting what has just been sent must be transmitted as well.
	if (!sync.hasUnsentInput(parsedValue)) {
		return;
	}

	// Note, that the sendEvent may have a huge latency, causing ghost updates for the user input.
	// Thus, immediately increase the request id, so that everybody knows, that any older responses are outdated.
	nextRID();

	if (force || props.ui.debounce?.disabled) {
		const rid = nextRID();
		serviceAdapter.sendEvent(new UpdateStateValueRequested(props.ui.inputValue, functionPointer, rid, parsedValue));
		sync.sent(parsedValue, rid);
		return;
	}

	debouncedInput();
}

function putValueInRange() {
	if (!isNumerical() || (!props.ui.numberOptions?.min && !props.ui.numberOptions?.max)) return;

	let numberVal = getNumberValue();
	numberVal = Math.max(props.ui.numberOptions?.min || 0, numberVal);
	if (props.ui.numberOptions?.max) numberVal = Math.min(props.ui.numberOptions?.max, numberVal);

	const formatted = formatValue(`${numberVal}`);
	if (formatted === inputValue.value) return;

	inputValue.value = formatted;
}

function onInputWheel(e: WheelEvent) {
	if (!isNumerical()) return;

	const up = e.deltaY < 0;
	const down = e.deltaY > 0;
	if (!up && !down) return;

	changeValue(up ? step.value : -step.value);
}

function changeValue(amount: number) {
	if (!isNumerical()) return;

	let numberVal = getNumberValue();
	numberVal += amount;
	numberVal = Math.max(props.ui.numberOptions?.min || 0, numberVal);
	if (props.ui.numberOptions?.max) numberVal = Math.min(props.ui.numberOptions?.max, numberVal);

	inputValue.value = formatValue(`${numberVal}`);
	submitInputValue(false);
}

function getNumberValue(): number {
	if (props.ui.keyboardOptions?.keyboardType === KeyboardTypeValues.KeyboardInteger) {
		return window.parseInt(parseInt(inputValue.value));
	} else if (props.ui.keyboardOptions?.keyboardType === KeyboardTypeValues.KeyboardFloat) {
		return window.parseFloat(parseFloat(inputValue.value));
	}

	return 0;
}

function isNumerical() {
	return (
		props.ui.keyboardOptions?.keyboardType == KeyboardTypeValues.KeyboardInteger ||
		props.ui.keyboardOptions?.keyboardType == KeyboardTypeValues.KeyboardFloat
	);
}

function isLanguageGerman() {
	return navigator.language.split('-')[0].toLowerCase() === 'de';
}

function onInputFocus() {
	if (!isNumerical()) return;

	const input = document.getElementById(id.value) as HTMLInputElement;
	if (input) input.select();
}

/**
 * Handles the focusout driven submit.
 *
 * Removing a focused element from the DOM makes the browser emit focusout, which is indistinguishable from the
 * user tabbing away: relatedTarget is null and the activeElement falls back to the body, exactly like a click on
 * an inert area. The element is also still connected at that point, so isConnected cannot be used either.
 *
 * Submitting in that situation writes the local text back into the bound server state and resurrects a value the
 * server has just discarded. The visible symptom is a chat input which refuses to clear after sending: the submit
 * handler empties the state, the re-rendering recreates this component, and the dying instance pushes its old
 * text back in, so the next rendering shows it again.
 *
 * onBeforeUnmount is guaranteed to run before the DOM node is detached and therefore before that focusout, which
 * makes it a reliable discriminator, see submitInputValue.
 */
function onFocusOut(): void {
	inputValue.value = formatValue(inputValue.value);
	submitInputValue(true);
}

function clearInputValue(): void {
	inputValue.value = '';
	submitInputValue(true);
	focusInput();
}

function focusInput(): void {
	(input.value ?? textarea.value)?.focus();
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
		const parsedValue = parseValue(inputValue.value);
		if (!sync.hasUnsentInput(parsedValue)) {
			return;
		}
		const rid = nextRID();
		serviceAdapter.sendEvent(new UpdateStateValueRequested(props.ui.inputValue, 0, rid, parsedValue));
		sync.sent(parsedValue, rid);
	}, debounceTime);
}

function calcAdditionalElementsWidths() {
	leadingWidth.value = leadingElement.value?.getBoundingClientRect().width || 0;
	trailingWidth.value = trailingElement.value?.getBoundingClientRect().width || 0;
}

function observeAdditionalElements() {
	const observer = new ResizeObserver(calcAdditionalElementsWidths);
	if (leadingElement.value) observer.observe(leadingElement.value);
	if (trailingElement.value) observer.observe(trailingElement.value);
	if (clearButton.value) observer.observe(clearButton.value);
}

/**
 * Validates the input value and submits it, if it is valid.
 * The '-' sign and the empty string are treated as 0.
 * If the input value is invalid, the value gets reset to the last known valid value.
 */
watch(inputValue, (newValue, oldValue) => {
	if (newValue == oldValue) {
		return;
	}
	const formattedValue = formatValue(newValue);
	if (inputValue.value != formattedValue) {
		inputValue.value = formattedValue;
	}
});

/**
 * Adopts values coming from the server.
 *
 * Outdated renderings (those which answer a request older than our last interaction) are already discarded globally
 * in App.vue based on the request tracing id. What that mechanism cannot catch is a *current* rendering, which still
 * carries an older value for this text field: the server renders on its own (request tracing id 0), e.g. because a
 * goroutine changed some state, or another component caused the rendering. Such a rendering cannot know what the
 * user has typed but not transmitted yet due to the debounce. Therefore we only adopt the server value while the
 * input still equals what we last sent: in that case the server knows everything we know and has decided.
 * Otherwise, the input and the pending debounce stay untouched. Neither is a rendering adopted, which may have been
 * made before the server received what we sent last, see TextFieldSync.
 *
 * This is what makes a server side reset work while the field keeps the focus, e.g. a chat input which is emptied
 * by its own submit handler. Note that an empty value is not transmitted at all by the protocol and thus arrives
 * as undefined, which is why a plain watcher on props.ui.value cannot observe a reset to the empty string.
 *
 * All of this only applies to the same field. An instance which now shows another bound state starts like a new one,
 * and text which has not been transmitted yet is dropped like the text of a removed field, see onFocusOut.
 */
watch(
	() => props.ui,
	(newValue) => {
		const initial = initialInput();
		if (sync.rebind(newValue.inputValue, parseValue(initial))) {
			clearTimeout(timer);
			inputValue.value = initial;
			return;
		}

		const serverValue = formatValue(newValue.value ?? '');
		if (!sync.adopt(parseValue(inputValue.value), parseValue(serverValue), renderedRID())) {
			return;
		}

		clearTimeout(timer);
		inputValue.value = serverValue;
	}
);

watch(inputValue, () => nextTick(resizeTextarea));
onBeforeUnmount(() => {
	unmounting = true;
	clearTimeout(timer);
	sync.handOver(parseValue(inputValue.value));
});

/**
 * Goes on with the unsent text of the field, which has shown the same state, until this rendering moved it here. This
 * is either a new instance or one, which a stack has reused.
 */
function takeOverInput(): void {
	const input = sync.takeOver();
	if (input === undefined) {
		return;
	}

	inputValue.value = formatValue(input);
	submitInputValue(false);
}

onUpdated(takeOverInput);

onMounted(() => {
	if (preSubmitGroup) preSubmitGroup.join(() => submitInputValue(true));
	takeOverInput();
	resizeTextarea();
	calcAdditionalElementsWidths();
	observeAdditionalElements();
});

// TODO check :id="idPrefix + props.ui.id.toString()"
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
			:optional="ui.optional"
			:readonly="ui.readOnly"
		>
			<div class="relative flex flex-col">
				<!-- Leading view -->
				<div v-if="props.ui.leading" ref="leadingElement" class="additional-left" aria-hidden="true">
					<UiGeneric :ui="props.ui.leading" />
				</div>

				<input
					v-if="!props.ui.lines"
					:id="id"
					ref="input"
					v-model="inputValue"
					:autocomplete="ui.autocomplete"
					class="input-field"
					:style="inputStyle"
					:disabled="props.ui.disabled"
					type="text"
					:inputmode="inputMode"
					:placeholder="ui.placeholder"
					:readonly="ui.readOnly"
					:tabindex="ui.readOnly ? -1 : undefined"
					:aria-description="ui.errorText || ui.supportingText"
					:aria-invalid="!!ui.errorText"
					:aria-label="ui.accessibilityLabel || ui.label"
					@keydown.enter="handleKeydownEnter"
					@keydown.up.prevent="onInputUp"
					@keydown.down.prevent="onInputDown"
					@focus="onInputFocus"
					@focusout="onFocusOut"
					@input="submitInputValue(false)"
					@wheel="onInputWheel"
				/>
				<textarea
					v-if="props.ui.lines"
					:id="id"
					ref="textarea"
					v-model="inputValue"
					:autocomplete="ui.autocomplete"
					class="input-field"
					:style="inputStyle"
					:disabled="props.ui.disabled"
					type="text"
					:rows="props.ui.lines"
					:placeholder="ui.placeholder"
					:readonly="ui.readOnly"
					:tabindex="ui.readOnly ? -1 : undefined"
					:aria-description="ui.errorText || ui.supportingText"
					:aria-invalid="!!ui.errorText"
					:aria-label="ui.accessibilityLabel || ui.label"
					@keydown.enter="handleKeydownEnter"
					@focusout="onFocusOut"
					@input="onTextareaInput(false)"
				/>

				<!-- Trailing view -->
				<div v-if="props.ui.trailing" ref="trailingElement" class="additional-right" aria-hidden="true">
					<UiGeneric :ui="props.ui.trailing" />
				</div>

				<!-- Clear button -->
				<button
					v-else-if="clearButtonVisible"
					ref="clearButton"
					type="button"
					class="button-tertiary square small additional-right clear-button"
					:aria-label="$t('text-field.clear')"
					@click="clearInputValue"
				>
					<CloseIcon class="size-3" />
				</button>
			</div>
		</InputWrapper>
	</div>
</template>

<style scoped>
@reference '@/assets/css/tailwind.css';
/*
 A disabled control ignores the pointer, see InputWrapper. The text of a disabled text field can still be selected, e.g.
 to copy it, and a long one scrolls.
*/
.input-field:disabled {
	@apply pointer-events-auto !cursor-text;
}

/*
 The browser dispatches no click for a disabled input, not even to the views around it. A view, which is clickable or
 draggable itself, would not react where the field is, e.g. the preview in the form editor. So the pointer goes through
 the field there.
*/
:is(a, button, .cursor-pointer, [style*='cursor: pointer'], [draggable='true'], .vue-flow__node) .input-field:disabled {
	@apply pointer-events-none;
}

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

.clear-button {
	@apply size-8 p-1;
}
</style>
