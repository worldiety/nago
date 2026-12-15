<template>
	<InputWrapper
		:input-id="id"
		:label="label"
		:error="errorText"
		:help="supportingText"
		:disabled="disabled"
		:no-hover-effect="true"
		:optional="optional"
	>
		<div class="input-field relative z-0" :class="clearable ? '!pr-[4.5rem]' : '!pr-10'">
			<div ref="datepickerInputContainer">
				<!-- Editable start date parts -->
				<template v-if="dateSelected">
					<input
						v-model="editableStartDay"
						type="number"
						step="1"
						min="1"
						:max="totalDaysForEditableStartMonth"
						class="input-day arrows-none"
						:aria-label="`${label ?? ''} ${rangeMode ? 'Start Tag auswählen' : 'Tag auswählen'}`"
						onfocus="this.select()"
						:disabled="disabled"
						:aria-valuetext="`${editableStartDay}`"
						:aria-invalid="!!errorText"
						:aria-description="errorText || supportingText"
						@input="onInputInput"
						@beforeinput="onPartBeforeInput"
						@paste="onPartPaste"
						@blur="onInputBlur"
						@click.stop
					/>
					<span aria-hidden="true">.</span>
					<input
						v-model="editableStartMonth"
						type="number"
						step="1"
						min="1"
						max="12"
						class="input-month arrows-none"
						:aria-label="`${label ?? ''} ${rangeMode ? 'Start Monat auswählen' : 'Monat auswählen'}`"
						onfocus="this.select()"
						:disabled="disabled"
						:aria-valuetext="`${getMonthName(editableStartMonth)}`"
						:aria-invalid="!!errorText"
						:aria-description="errorText || supportingText"
						@input="onInputInput"
						@beforeinput="onPartBeforeInput"
						@paste="onPartPaste"
						@blur="onInputBlur"
						@click.stop
					/>
					<span aria-hidden="true">.</span>
					<input
						v-model="editableStartYear"
						type="number"
						step="1"
						:min="minYear || 0"
						:max="maxYear"
						class="input-year arrows-none"
						:aria-label="`${label ?? ''} ${rangeMode ? 'Start Jahr eingeben' : 'Jahr eingeben'}`"
						onfocus="this.select()"
						:disabled="disabled"
						:aria-valuetext="`${editableStartYear}`"
						:aria-invalid="!!errorText"
						:aria-description="errorText || supportingText"
						@input="onInputInput"
						@beforeinput="onPartBeforeInput"
						@paste="onPartPaste"
						@blur="onInputBlur"
						@click.stop
					/>
				</template>

				<!-- Editable end date parts-->
				<template v-if="dateSelected && rangeMode">
					<span class="mx-0.5" aria-hidden="true">-</span>
					<input
						v-model="editableEndDay"
						type="number"
						step="1"
						min="1"
						:max="totalDaysForEditableEndMonth"
						class="input-day arrows-none"
						:disabled="disabled"
						:aria-label="`${label ?? ''} Ende Tag auswählen`"
						:aria-valuetext="`${editableEndDay}`"
						:aria-invalid="!!errorText"
						:aria-description="errorText || supportingText"
						onfocus="this.select()"
						@input="onInputInput"
						@beforeinput="onPartBeforeInput"
						@paste="onPartPaste"
						@blur="onInputBlur"
						@click.stop
					/>
					<span aria-hidden="true">.</span>
					<input
						v-model="editableEndMonth"
						type="number"
						step="1"
						min="1"
						max="12"
						class="input-month arrows-none"
						:disabled="disabled"
						:aria-label="`${label ?? ''} Ende Monat auswählen`"
						:aria-valuetext="`${getMonthName(editableEndMonth)}`"
						:aria-invalid="!!errorText"
						:aria-description="errorText || supportingText"
						onfocus="this.select()"
						@input="onInputInput"
						@beforeinput="onPartBeforeInput"
						@paste="onPartPaste"
						@blur="onInputBlur"
						@click.stop
					/>
					<span aria-hidden="true">.</span>
					<input
						v-model="editableEndYear"
						type="number"
						step="1"
						:min="minYear || 0"
						:max="maxYear || 9999"
						class="input-year arrows-none"
						:disabled="disabled"
						:aria-label="`${label ?? ''} Ende Jahr eingeben`"
						:aria-valuetext="`${editableEndYear}`"
						:aria-invalid="!!errorText"
						:aria-description="errorText || supportingText"
						onfocus="this.select()"
						@input="onInputInput"
						@beforeinput="onPartBeforeInput"
						@paste="onPartPaste"
						@blur="onInputBlur"
						@click.stop
					/>
				</template>
			</div>

			<!-- Placeholder text -->
			<p v-if="!dateSelected" class="text-placeholder-text">
				{{ $t('datepicker.select') }}
			</p>

			<!-- Clear button of an optional field, which removes the selected date -->
			<button
				v-if="clearable"
				type="button"
				class="button-tertiary square small clear-right overlay-button"
				:aria-label="`${label ?? ''} ${rangeMode ? $t('datepicker.clearRange') : $t('datepicker.clear')}`"
				@click="onClearButtonClick"
			>
				<CloseIcon class="size-3" aria-hidden="true" />
			</button>

			<!-- Clickable calendar icon -->
			<button
				:id="id"
				ref="calendarButton"
				type="button"
				class="button-tertiary square small additional-right overlay-button"
				tabindex="0"
				role="button"
				:aria-label="datepickerCalendarAriaLabel"
				:disabled="disabled"
				:aria-invalid="!!errorText"
				:aria-description="errorText || supportingText"
				@click="onCalendarButtonClick"
				@keydown.enter.prevent="onCalendarButtonClick"
			>
				<Calendar class="w-4" aria-hidden="true" />
			</button>
		</div>
	</InputWrapper>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUpdated, ref, useTemplateRef, watch } from 'vue';
import Calendar from '@/assets/svg/calendar.svg';
import CloseIcon from '@/assets/svg/close.svg';
import { CLEARED_DATE, isClearable } from '@/components/datepicker/datepickerClear';
import {
	type DatePart,
	PartAdvance,
	type TypedDate,
	clampDay,
	clampMonth,
	isDateSeparator,
	isPartComplete,
	parseTypedDate,
} from '@/components/datepicker/datepickerTyping';
import { formatDateWithWeekday } from '@/components/datepicker/formatDate';
import InputWrapper from '@/components/shared/InputWrapper.vue';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import type { DateData, DatePickerStyleValues } from '@/shared/proto/nprotoc_gen';
import { UpdateStateValueRequested, UpdateStateValues2Requested } from '@/shared/proto/nprotoc_gen';

const props = defineProps<{
	id: string;
	// value containing the selected start date
	value?: DateData;
	label?: string;
	errorText?: string;
	supportingText?: string;
	disabled?: boolean;
	datepickerStyle?: DatePickerStyleValues;
	datepickerExpanded: boolean;
	selectedStartDate?: Date;
	selectedEndDate?: Date;
	rangeMode: boolean;
	// needed by Nago to submit updated dates
	inputValue?: number;
	// needed by Nago to submit updated dates
	endInputValue?: number;
	minYear?: number;
	maxYear?: number;
	optional?: boolean;
}>();

const emit = defineEmits<{
	(e: 'showDatepicker'): void;
}>();

const serviceAdapter = useServiceAdapter();
const datepickerInputContainer = useTemplateRef('datepickerInputContainer');
const calendarButton = useTemplateRef('calendarButton');
const editableStartYear = ref<number>(0);
const editableStartMonth = ref<number>(1);
const editableStartDay = ref<number>(1);
const editableEndYear = ref<number>(0);
const editableEndMonth = ref<number>(1);
const editableEndDay = ref<number>(1);
const partAdvance = new PartAdvance();

const totalDaysForEditableStartMonth = computed((): number => {
	const editableStartMonthDate = new Date(editableStartYear.value, editableStartMonth.value, 0, 0, 0, 0, 0);
	return editableStartMonthDate.getDate();
});

const totalDaysForEditableEndMonth = computed((): number => {
	const editableEndMonthDate = new Date(editableEndYear.value, editableEndMonth.value, 0, 0, 0, 0, 0);
	return editableEndMonthDate.getDate();
});

const dateSelected = computed((): boolean => {
	if (!props.value) {
		return false;
	}

	if (!props.value.year) {
		return false;
	}

	return !!props.selectedStartDate && (!props.rangeMode || !!props.selectedEndDate);
});

const clearable = computed((): boolean => isClearable(props.optional, props.disabled, dateSelected.value));

const datepickerCalendarAriaLabel = computed((): string => {
	if (props.rangeMode) {
		return `${props.label ?? ''} Zeitraumauswahldialog öffnen, ${screenreaderDateFormatted.value}`;
	}
	return `${props.label ?? ''} Datumsauswahldialog öffnen, ${screenreaderDateFormatted.value}`;
});

const screenreaderDateFormatted = computed((): string => {
	// an empty field holds today in its hidden parts, which must not be announced as the selected date
	if (!dateSelected.value) {
		return props.rangeMode ? 'Kein Zeitraum ausgewählt' : 'Kein Datum ausgewählt';
	}

	const editableStartDate = new Date(
		editableStartYear.value,
		editableStartMonth.value - 1,
		editableStartDay.value,
		0,
		0,
		0,
		0
	);
	if (!props.rangeMode) {
		return `Ausgewähltes Datum: ${formatDateWithWeekday(editableStartDate)}`;
	}

	const editableEndDate = new Date(
		editableEndYear.value,
		editableEndMonth.value - 1,
		editableEndDay.value,
		0,
		0,
		0,
		0
	);
	return `Ausgewählter Zeitraum: ${formatDateWithWeekday(editableStartDate)} bis ${formatDateWithWeekday(editableEndDate)}`;
});

function getMonthName(month: number): string {
	const monthIndex = month - 1;
	const date = new Date(0, monthIndex);
	return date.toLocaleString('default', { month: 'long' });
}

function isEditableEndDateBeforeEditableStartDate() {
	if (!props.rangeMode) {
		return false;
	}

	const editableStartDate = new Date(
		editableStartYear.value,
		editableStartMonth.value,
		editableStartDay.value,
		0,
		0,
		0,
		0
	);
	const editableEndDate = new Date(editableEndYear.value, editableEndMonth.value, editableEndDay.value, 0, 0, 0, 0);
	return editableEndDate < editableStartDate;
}

function swapEditableDates() {
	const tempStartDay = editableStartDay.value;
	const tempStartMonth = editableStartMonth.value;
	const tempStartYear = editableStartYear.value;

	editableStartDay.value = editableEndDay.value;
	editableStartMonth.value = editableEndMonth.value;
	editableStartYear.value = editableEndYear.value;

	editableEndDay.value = tempStartDay;
	editableEndMonth.value = tempStartMonth;
	editableEndYear.value = tempStartYear;
}

function onInputInput(event: Event) {
	const input = event.target as HTMLInputElement;
	if (!input) return;

	fixInputRange(input);
	fixAllInputDecimals();

	// only typed digits move the focus on, not the arrow keys, which step the value
	if ((event as InputEvent).inputType === 'insertText' && isPartComplete(datePartOf(input), input.value)) {
		partAdvance.advancedAfterDigits();
		focusNextPart(input);
	}
}

// onPartBeforeInput sees every insertion into a part before the number input takes it, from a keyboard, a virtual
// keyboard or an input method alike, which a keydown handler does not.
function onPartBeforeInput(event: InputEvent) {
	const input = event.target as HTMLInputElement;
	if (!input) return;

	if (event.inputType !== 'insertText' || !event.data) {
		partAdvance.edited();
		return;
	}

	if (event.data.length > 1) {
		// several characters at once, from an input method or autofill: digits go into the part, a whole date into all
		// parts, and anything else nowhere, because the number input would hold it as an invalid value
		if (/^\d+$/.test(event.data)) return;

		event.preventDefault();
		const date = parseTypedDate(event.data);
		if (date) {
			setParts(input, date);
		}
		return;
	}

	if (isDateSeparator(event.data)) {
		// a part never takes a decimal point or a sign, so a separator never reaches the number input
		event.preventDefault();
	}

	if (partAdvance.typed(event.data)) {
		focusNextPart(input);
	}
}

function onPartPaste(event: ClipboardEvent) {
	const input = event.target as HTMLInputElement;
	const date = parseTypedDate(event.clipboardData?.getData('text') ?? '');
	if (!input || !date) return;

	event.preventDefault();
	setParts(input, date);
}

// setParts sets the parts of the date, to which input belongs, to a whole typed or pasted date.
function setParts(input: HTMLInputElement, date: TypedDate) {
	const parts = partInputs();
	if (props.rangeMode && parts.indexOf(input) >= 3) {
		editableEndDay.value = date.day;
		editableEndMonth.value = date.month;
		editableEndYear.value = date.year;
	} else {
		editableStartDay.value = date.day;
		editableStartMonth.value = date.month;
		editableStartYear.value = date.year;
	}
	nextTick(fixAllInputDecimals);
}

function partInputs(): HTMLInputElement[] {
	return Array.from(datepickerInputContainer.value?.querySelectorAll('input') ?? []);
}

function datePartOf(input: HTMLInputElement): DatePart {
	if (input.classList.contains('input-day')) return 'day';
	if (input.classList.contains('input-month')) return 'month';
	return 'year';
}

function focusNextPart(input: HTMLInputElement) {
	const parts = partInputs();
	const next = parts[parts.indexOf(input) + 1];
	if (!next) return;

	next.focus();
	next.select();
}

function onInputBlur(event: FocusEvent) {
	const input = event.target as HTMLInputElement;
	if (!input) return;

	normalizeEditableValues();
	fixInputDecimals(input);
	// normalizing may have raised the value, which the input shows only after the next rendering
	nextTick(fixAllInputDecimals);
	trySubmitSelection(event);
}

function isValidDatePart(value: unknown): boolean {
	return typeof value === 'number' && Number.isFinite(value);
}

// a cleared input sets its model to an empty string, which must not be submitted. Such parts are reset to the
// previously selected date instead. Years out of range are clamped.
function normalizeEditableValues() {
	const now = new Date();
	const start = props.selectedStartDate ?? now;
	if (!isValidDatePart(editableStartDay.value)) editableStartDay.value = start.getDate();
	if (!isValidDatePart(editableStartMonth.value)) editableStartMonth.value = start.getMonth() + 1;
	if (!isValidDatePart(editableStartYear.value)) editableStartYear.value = start.getFullYear();

	const end = props.selectedEndDate ?? now;
	if (!isValidDatePart(editableEndDay.value)) editableEndDay.value = end.getDate();
	if (!isValidDatePart(editableEndMonth.value)) editableEndMonth.value = end.getMonth() + 1;
	if (!isValidDatePart(editableEndYear.value)) editableEndYear.value = end.getFullYear();

	// no part is limited to its minimum while typing, thus each must be clamped once the input is left
	editableStartYear.value = clampYear(editableStartYear.value);
	editableEndYear.value = clampYear(editableEndYear.value);
	editableStartMonth.value = clampMonth(editableStartMonth.value);
	editableEndMonth.value = clampMonth(editableEndMonth.value);
	editableStartDay.value = clampDay(editableStartDay.value, editableStartMonth.value, editableStartYear.value);
	editableEndDay.value = clampDay(editableEndDay.value, editableEndMonth.value, editableEndYear.value);
}

function clampYear(year: number): number {
	return Math.min(props.maxYear || 9999, Math.max(props.minYear || 0, year));
}

function fixInputRange(input: HTMLInputElement) {
	// no part is limited to its minimum while typing: a day or month starts with 0 as in 05, which raising it to 1
	// would turn into 15, and a year is entered digit by digit; normalizeEditableValues applies the minimum once the
	// input is left
	const max = input.max;
	if (max && input.valueAsNumber > parseInt(max)) {
		input.value = max;
	}
}

function fixInputDecimals(input: HTMLInputElement) {
	if (input.classList.contains('input-day') || input.classList.contains('input-month')) {
		const value = input.value;
		if (value.length === 1) {
			input.value = `0${value}`;
		}
	}
}

function trySubmitSelection(event: FocusEvent) {
	if (!event.relatedTarget) {
		return;
	}

	const relatedNode = event.relatedTarget as Node;
	if (!datepickerInputContainer.value?.contains(relatedNode)) {
		// Focus left datepicker input container so update the selection
		submitSelection();
	}
}

function submitSelection() {
	normalizeEditableValues();

	if (isEditableEndDateBeforeEditableStartDate()) {
		swapEditableDates();
	}

	const updatedStartDay = editableStartDay.value;
	const updatedStartMonth = editableStartMonth.value;
	const updatedEndDay = editableEndDay.value;
	const updatedEndMonth = editableEndMonth.value;

	if (props.rangeMode) {
		serviceAdapter.sendEvent(
			new UpdateStateValues2Requested(
				props.inputValue,
				JSON.stringify({
					d: updatedStartDay,
					m: updatedStartMonth,
					y: editableStartYear.value,
				}),
				props.endInputValue,
				JSON.stringify({
					d: updatedEndDay,
					m: updatedEndMonth,
					y: editableEndYear.value,
				}),
				0,
				nextRID()
			)
		);
	} else {
		serviceAdapter.sendEvent(
			new UpdateStateValueRequested(
				props.inputValue,
				0,
				nextRID(),
				JSON.stringify({
					d: updatedStartDay,
					m: updatedStartMonth,
					y: editableStartYear.value,
				})
			)
		);
	}
}

function setInitialStartDate() {
	const now = new Date();
	now.setHours(0, 0, 0, 0);

	if (props.selectedStartDate) {
		editableStartYear.value = props.selectedStartDate.getFullYear();
		editableStartMonth.value = props.selectedStartDate.getMonth() + 1;
		editableStartDay.value = props.selectedStartDate.getDate();
	} else {
		editableStartYear.value = now.getFullYear();
		editableStartMonth.value = now.getMonth() + 1;
		editableStartDay.value = now.getDate();
	}
}

function setInitialEndDate() {
	const now = new Date();
	now.setHours(0, 0, 0, 0);

	if (props.selectedEndDate) {
		editableEndYear.value = props.selectedEndDate.getFullYear();
		editableEndMonth.value = props.selectedEndDate.getMonth() + 1;
		editableEndDay.value = props.selectedEndDate.getDate();
	} else {
		editableEndYear.value = now.getFullYear();
		editableEndMonth.value = now.getMonth() + 1;
		editableEndDay.value = now.getDate();
	}
}

function fixAllInputDecimals() {
	if (!datepickerInputContainer.value) return;
	const inputs = datepickerInputContainer.value.querySelectorAll('input');
	inputs.forEach((input) => {
		if (document.activeElement !== input) {
			fixInputDecimals(input as HTMLInputElement);
		}
	});
}

// onClearButtonClick removes the selected date or range: the states become the zero date, which the backend shows as
// an empty field. The button vanishes with the date, so the focus moves to the calendar button of the same field.
function onClearButtonClick() {
	if (!clearable.value) return;

	if (props.rangeMode) {
		serviceAdapter.sendEvent(
			new UpdateStateValues2Requested(
				props.inputValue,
				CLEARED_DATE,
				props.endInputValue,
				CLEARED_DATE,
				0,
				nextRID()
			)
		);
	} else {
		serviceAdapter.sendEvent(new UpdateStateValueRequested(props.inputValue, 0, nextRID(), CLEARED_DATE));
	}

	calendarButton.value?.focus();
}

function onCalendarButtonClick() {
	if (props.disabled) return;
	emit('showDatepicker');
}

function init() {
	setInitialStartDate();
	setInitialEndDate();

	watch(() => props.selectedStartDate, setInitialStartDate);
	watch(() => props.selectedEndDate, setInitialEndDate);
}

init();
onMounted(fixAllInputDecimals);
onUpdated(fixAllInputDecimals);
watch(dateSelected, () => nextTick(fixAllInputDecimals));
</script>
<style scoped>
@reference '@/assets/css/tailwind.css';
.input-day,
.input-month,
.input-year {
	@apply appearance-none bg-transparent text-center;
	@apply focus:outline-offset-2;

	&.input-day,
	&.input-month {
		@apply w-6;
	}

	&.input-year {
		@apply w-12;
	}
}

.additional-right {
	@apply absolute top-1/2 right-1.5 -translate-y-1/2;
}

.clear-right {
	@apply absolute top-1/2 right-10 -translate-y-1/2;
}

.overlay-button {
	@apply size-8 p-1;
}
</style>
