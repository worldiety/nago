<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->
<template>
	<div
		ref="container"
		class="select-ora"
		:class="{
			active: dropdownVisible,
			shifted: isShifted,
			flipped: isFlipped,
		}"
	>
		<div v-if="props.ui.leading" ref="leading" class="leading">
			<UiGeneric :ui="props.ui.leading" />
		</div>

		<input
			:id="id"
			ref="combobox"
			:value="valueLabel"
			class="input-field !pr-8 cursor-pointer"
			:disabled="props.ui.disabled"
			:style="{ paddingLeft: paddingLeft ? `${paddingLeft}px` : undefined }"
			:aria-expanded="dropdownVisible"
			aria-haspopup="menu"
			:aria-controls="`${id}-dropdown`"
			:aria-description="ui.errorText || ui.supportingText"
			:aria-invalid="!!ui.errorText"
			role="combobox"
			readonly
			@click="toggleDropdown(undefined)"
			@keydown.space.exact.prevent="onComboboxSpace"
		/>
		<div class="chevron">
			<ArrowDownIcon class="size-3" />
		</div>

		<div
			:id="`${id}-dropdown`"
			ref="dropdown"
			class="dropdown"
			:class="{ visible: dropdownVisible }"
			:style="{ ...floatingStyles, minWidth: `${dropdownMinWidth}px` }"
			aria-modal="true"
			:aria-label="ui.label || undefined"
		>
			<div v-if="ui.dropdownInfo || ui.searchable" class="adds">
				<div v-if="ui.dropdownInfo" class="info">
					{{ ui.dropdownInfo }}
				</div>
				<div v-if="ui.searchable" class="search">
					<InputWrapper :wrapper-style="InputWrapperStyle.REDUCED">
						<input
							ref="searchInput"
							v-model="filter"
							class="input-field"
							:placeholder="$t('dropdown.search.placeholder')"
							role="searchbox"
						/>
					</InputWrapper>
					<MagnifierIcon aria-hidden="true" />
				</div>
			</div>
			<div ref="options" class="options overflow-y-auto" role="listbox" :aria-label="ui.label || undefined">
				<template v-if="filteredOptions.length">
					<button
						v-for="option in filteredOptions"
						:key="`select_${id}_${option.value}`"
						type="button"
						:value="option.value"
						:disabled="option.disabled"
						role="option"
						tabindex="-1"
						@click="selectOption(option)"
					>
						<span>
							{{ option.label }}
						</span>
						<span v-if="option.description" class="description">
							{{ option.description }}
						</span>
					</button>
				</template>
				<template v-else>
					<div class="no-options">
						{{ $t('dropdown.search.no-results') }}
					</div>
				</template>
			</div>
		</div>
	</div>
</template>
<script lang="ts" setup>
import { computed, nextTick, onMounted, onUnmounted, ref, useTemplateRef } from 'vue';
import { Select, SelectOption, TextFieldStyleValues } from '@/shared/proto/nprotoc_gen';
import { autoUpdate, flip, Middleware, offset, shift, useFloating } from '@floating-ui/vue';
import ArrowDownIcon from '@/assets/svg/chevron-down.svg';
import MagnifierIcon from '@/assets/svg/magnifier.svg';
import { InputWrapperStyle } from '@/components/shared/inputWrapperStyle';
import InputWrapper from '@/components/shared/InputWrapper.vue';
import UiGeneric from '@/components/UiGeneric.vue';
import { ModalManager } from '@/components/shared/modalManager';

interface Props {
	ui: Select;
	id: string;
}

interface Emits {
	(e: 'update:modelValue', value: string | undefined): void;
}

const props = defineProps<Props>();
const emit = defineEmits<Emits>();

const container = ref();
const leading = useTemplateRef('leading');
const searchInput = useTemplateRef<HTMLInputElement>('searchInput');
const combobox = useTemplateRef<HTMLInputElement>('combobox');
const dropdown = ref();
const options = ref();
const dropdownVisible = ref(false);
const filter = ref('');
const dropdownMinWidth = ref<number>();

let typeaheadBuffer = '';
let typeaheadTimeout: ReturnType<typeof setTimeout> | undefined;

const { floatingStyles, middlewareData } = useFloating(container, dropdown, {
	placement: 'bottom-start',
	strategy: 'fixed',
	whileElementsMounted: autoUpdate,
	middleware: [
		offset(props.ui.style === TextFieldStyleValues.TextFieldReduced ? 0 : 8),
		flip(),
		props.ui.style !== TextFieldStyleValues.TextFieldReduced ? shift({ crossAxis: true }) : undefined,
	].filter((m) => !!m) as Middleware[],
});

const isFlipped = computed<boolean>(() => {
	return middlewareData.value.flip?.index === 2;
});

const isShifted = computed<boolean>(() => {
	return !!middlewareData.value.shift?.y;
});

const valueLabel = computed<string>(() => {
	if (!props.ui.value || !props.ui.options?.value.length) return '';
	return props.ui.options.value.find((o) => o.value === props.ui.value)?.label || '';
});

const paddingLeft = computed<number | undefined>(() => {
	return leading.value?.offsetWidth;
});

const filteredOptions = computed<SelectOption[]>(() => {
	return (
		props.ui.options?.value.filter((o) => {
			return o.label
				?.toLowerCase()
				.split(' ')
				.some((l) => {
					return filter.value
						.toLowerCase()
						.split(' ')
						.some((f) => l.includes(f));
				});
		}) ?? []
	);
});

function toggleDropdown(visible?: boolean) {
	dropdownVisible.value = visible ?? !dropdownVisible.value;

	if (dropdownVisible.value) {
		// capture phase, so that the dropdown's own tab handling runs before the one of the ModalManager
		addEventListener('keydown', onWindowKeyDown, true);
		nextTick(() => {
			if (!dropdownVisible.value) return;
			// like a modal dialog, the background becomes inert, so that screen readers cannot leave the dropdown
			ModalManager.pushDialog(dropdown.value);
			if (props.ui.searchable) searchInput.value?.focus();
			else focusInitialOption();
		});
	}
	if (!dropdownVisible.value) {
		const hadFocus = !!dropdown.value?.contains(document.activeElement);
		// the combobox gets the focus back below, but only if the focus was within the dropdown
		if (dropdown.value) ModalManager.popDialog(dropdown.value, false);
		resetDropdown();
		if (hadFocus) combobox.value?.focus();
	}
}

function onComboboxSpace() {
	// while typing ahead, a space is part of the search term and must not close the dropdown
	if (dropdownVisible.value && typeaheadBuffer) return;
	toggleDropdown(undefined);
}

function selectOption(option: SelectOption) {
	toggleDropdown(false);
	emit('update:modelValue', option.value);
}

function resetDropdown() {
	removeEventListener('keydown', onWindowKeyDown, true);
	filter.value = '';
	resetTypeahead();
	if (options.value) (options.value as HTMLElement).scrollTo(0, 0);
}

function resetTypeahead() {
	typeaheadBuffer = '';
	clearTimeout(typeaheadTimeout);
	typeaheadTimeout = undefined;
}

function onWindowKeyDown(event: KeyboardEvent) {
	if (event.key === 'Escape') {
		// an underlying modal must not be dismissed as well
		event.preventDefault();
		event.stopPropagation();
		toggleDropdown(false);
		return;
	}

	if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
		event.preventDefault();
		focusAdjacentOption(event.key === 'ArrowDown' ? 1 : -1);
		return;
	}

	if (event.key === 'Tab') {
		// keep the focus inside the dropdown while it is open
		event.preventDefault();
		const isOptionFocused = getOptionButtons().includes(document.activeElement as HTMLButtonElement);
		if (isOptionFocused) {
			searchInput.value?.focus();
		} else if (document.activeElement === searchInput.value || !props.ui.searchable) {
			focusFirstAvailableOption();
		} else {
			searchInput.value?.focus();
		}
		return;
	}

	if (isPrintableKey(event)) handlePrintableKey(event);
}

function isPrintableKey(event: KeyboardEvent): boolean {
	return event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey;
}

function handlePrintableKey(event: KeyboardEvent) {
	if (props.ui.searchable) {
		const input = searchInput.value;
		if (!input || document.activeElement === input) return;
		// a space on a focused option selects it instead of being typed into the search
		if (event.key === ' ' && getOptionButtons().includes(document.activeElement as HTMLButtonElement)) return;
		event.preventDefault();
		filter.value += event.key;
		input.focus();
		return;
	}

	// a space only belongs to the typeahead if the user is already typing, otherwise it activates the focused element
	if (event.key === ' ' && !typeaheadBuffer) return;
	event.preventDefault();
	typeahead(event.key);
}

function typeahead(char: string) {
	clearTimeout(typeaheadTimeout);
	typeaheadTimeout = setTimeout(resetTypeahead, 500);
	typeaheadBuffer += char.toLowerCase();

	const match = getOptionButtons()
		.map((button, index) => ({ button, label: filteredOptions.value[index]?.label?.toLowerCase() ?? '' }))
		.find((c) => !c.button.disabled && c.label.startsWith(typeaheadBuffer));
	if (match) focusOptionButton(match.button);
}

function getOptionButtons(): HTMLButtonElement[] {
	if (!options.value) return [];
	return Array.from((options.value as HTMLElement).querySelectorAll<HTMLButtonElement>('button[role="option"]'));
}

function focusOptionButton(button: HTMLButtonElement) {
	button.focus({ preventScroll: true });
	button.scrollIntoView({ block: 'nearest' });
}

function focusFirstAvailableOption() {
	const firstOption = getOptionButtons().find((b) => !b.disabled);
	if (firstOption) focusOptionButton(firstOption);
}

function focusInitialOption() {
	const selectedIndex = filteredOptions.value.findIndex((o) => o.value === props.ui.value);
	const selectedButton = getOptionButtons()[selectedIndex];
	if (selectedButton && !selectedButton.disabled) focusOptionButton(selectedButton);
	else focusFirstAvailableOption();
}

function focusAdjacentOption(direction: 1 | -1) {
	const optionButtons = getOptionButtons().filter((b) => !b.disabled);
	if (!optionButtons.length) return;

	const currentIndex = optionButtons.indexOf(document.activeElement as HTMLButtonElement);
	let nextIndex: number;
	if (currentIndex === -1) {
		nextIndex = direction === 1 ? 0 : optionButtons.length - 1;
	} else {
		nextIndex = (currentIndex + direction + optionButtons.length) % optionButtons.length;
	}

	focusOptionButton(optionButtons[nextIndex]);
}

function calcDropdownMinWidth() {
	if (!container.value) return;

	let minWidth = container.value.clientWidth;

	if (props.ui.style === TextFieldStyleValues.TextFieldReduced) {
		const dropdown = container.value.querySelector('.dropdown');
		if (!dropdown) return minWidth;
		const negativeMargin = parseFloat(getComputedStyle(dropdown).marginLeft.replaceAll('px', ''));
		minWidth += 2 * Math.abs(negativeMargin);
	}

	dropdownMinWidth.value = minWidth;
}

function onWindowPointerDown(event: PointerEvent) {
	if (!dropdownVisible.value) return;
	// the inert combobox receives no events, so a click on it has to be detected by its position
	if (!isPointOnCombobox(event) && isTargetInDropdown(event.target as Node | null)) return;
	toggleDropdown(false);
}

function isTargetInDropdown(target: Node | null): boolean {
	return !!target && !!dropdown.value?.contains(target);
}

function isPointOnCombobox(event: PointerEvent): boolean {
	if (!combobox.value) return false;
	const rect = combobox.value.getBoundingClientRect();
	return (
		event.clientX >= rect.left &&
		event.clientX <= rect.right &&
		event.clientY >= rect.top &&
		event.clientY <= rect.bottom
	);
}

function onWindowBlur() {
	toggleDropdown(false);
}

onMounted(() => {
	calcDropdownMinWidth();
	const observer = new ResizeObserver(calcDropdownMinWidth);
	observer.observe(container.value);

	window.addEventListener('pointerdown', onWindowPointerDown);
	window.addEventListener('blur', onWindowBlur);
});

onUnmounted(() => {
	window.removeEventListener('pointerdown', onWindowPointerDown);
	window.removeEventListener('blur', onWindowBlur);
	removeEventListener('keydown', onWindowKeyDown, true);
	if (dropdown.value) ModalManager.popDialog(dropdown.value, false);
	resetTypeahead();
});
</script>
<style scoped>
@reference '@/assets/css/tailwind.css';
.select-ora {
	@apply relative;

	.leading {
		@apply absolute inset-y-0 left-0 pl-2 pr-1 flex items-center pointer-events-none;
	}

	input {
		&:hover + .chevron {
			@apply text-I0;
		}
	}

	.chevron {
		@apply absolute inset-y-0 right-0 pr-3 pl-1 flex items-center pointer-events-none;
	}

	.dropdown {
		@apply hidden max-h-80 rounded-lg bg-M4 px-1.5 z-30 shadow-md overscroll-none;

		.adds {
			@apply flex flex-col gap-px px-1.5 pt-1.5;

			.info {
				@apply border-b border-I0 pb-2 pt-1;
			}

			.search {
				@apply relative;

				input {
					@apply pl-7 border-solid border-I0 shadow-none;
					@apply placeholder:text-sm placeholder:text-SI0 dark:placeholder:text-ST0;
				}

				svg {
					@apply absolute left-1 top-1/2 -translate-y-1/2 size-3.5 fill-current;
				}
			}
		}

		.options {
			@apply w-full grow py-2;

			button[role='option'] {
				@apply flex flex-col w-full text-left p-1.5 rounded-sm;
				@apply hover:bg-I0/20 hover:text-I0;
				@apply focus-visible:bg-I0/20 focus-visible:text-I0 focus-visible:outline-none;

				.description {
					@apply text-sm text-M7 leading-tight -mt-0.5;
				}

				&[disabled] {
					@apply opacity-50 pointer-events-none;
				}
			}

			.no-options {
				@apply py-4 text-sm text-ST0 text-center;
			}
		}

		&.visible {
			@apply flex flex-col;
		}
	}

	&.active {
		.leading {
			@apply z-40;
		}

		.chevron {
			@apply -scale-y-100;
		}
	}

	&.outlined {
		&.active {
			input {
				@apply shadow-md bg-M2;
			}
		}

		.dropdown {
			@apply pt-0;
		}
	}

	&.reduced {
		.chevron {
			@apply pr-0;
		}

		.dropdown {
			min-width: calc(100% + 1.5rem); /* 100% + Tailwind 6 */
			@apply -mx-3 -mt-10 pt-10;
		}

		&.active {
			& > input {
				@apply z-40;
			}

			.chevron {
				@apply z-40;
			}
		}

		&.flipped {
			& > input {
				@apply !border-b-transparent border-t -mt-px;
			}

			.dropdown {
				@apply mt-10 pt-0 pb-10;
			}
		}
	}
}
</style>
