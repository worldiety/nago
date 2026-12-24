<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->
<template>
	<div class="ui-select" :style="frameStyles">
		<InputWrapper
			:input-id="id"
			:wrapper-style="inputWrapperStyleFrom(props.ui.style)"
			:label="props.ui.label"
			:error="props.ui.errorText"
			:help="props.ui.supportingText"
			:disabled="props.ui.disabled"
			:optional="ui.optional"
		>
			<div class="relative">
				<SelectORA
					v-if="ui.oRADropdown"
					:id="id"
					:class="styleClass"
					:ui="ui"
					:style="inputStyle"
					@update:model-value="select"
				/>
				<SelectDefault
					v-else
					:id="id"
					:model-value="selectedValue"
					:class="styleClass"
					:ui="ui"
					:style="inputStyle"
					@update:model-value="select"
				/>
			</div>
		</InputWrapper>
	</div>
</template>
<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import InputWrapper from '@/components/shared/InputWrapper.vue';
import { frameCSS } from '@/components/shared/frame';
import { inputWrapperStyleFrom } from '@/components/shared/inputWrapperStyle';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import type { Select } from '@/shared/proto/nprotoc_gen';
import { TextFieldStyleValues, UpdateStateValueRequested } from '@/shared/proto/nprotoc_gen';
import SelectDefault from '@/components/select/SelectDefault.vue';
import SelectORA from '@/components/select/SelectORA.vue';
import { randomID } from '@/components/shared/util';

const props = defineProps<{
	ui: Select;
}>();

const serviceAdapter = useServiceAdapter();
const selectedValue = ref(props.ui.value);

const id = computed<string>(() => {
	if (props.ui.id) {
		return props.ui.id;
	}

	return randomID();
});

const styleClass = computed<string>(() => {
	switch (props.ui.style) {
		case TextFieldStyleValues.TextFieldBasic:
			return 'basic';
		case TextFieldStyleValues.TextFieldOutlined:
			return 'outlined';
		case TextFieldStyleValues.TextFieldReduced:
			return 'reduced';
		default:
			return 'outlined';
	}
});

const frameStyles = computed<string>(() => {
	const styles = frameCSS(props.ui.frame);

	return styles.join(';');
});

const inputStyle = computed<string>(() => {
	const styles: string[] = [];

	if (props.ui.style == TextFieldStyleValues.TextFieldBasic) {
		styles.push('display:inline', 'background:unset');

		return styles.join(';');
	}

	return '';
});

watch(
	() => props.ui.value,
	(newValue) => {
		if (selectedValue.value !== newValue) {
			selectedValue.value = newValue;
		}
	}
);

/**
 * select sends, what the user has selected. A value of the server must never be sent back: an accordion shows its content
 * twice to measure it, so the server would get it twice as well, and it could overwrite a newer selection.
 */
function select(value: string | undefined): void {
	if (selectedValue.value === value) return;

	selectedValue.value = value;
	serviceAdapter.sendEvent(new UpdateStateValueRequested(props.ui.inputValue, 0, nextRID(), value));
}
</script>
