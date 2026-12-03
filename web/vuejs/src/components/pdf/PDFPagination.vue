<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->
<template>
	<div class="pdf-pagination" role="group" :aria-label="$t('pdf.pagination')">
		<button
			type="button"
			:title="$t('pdf.previousPage')"
			:aria-label="$t('pdf.previousPage')"
			:disabled="currentPage <= 1"
			@click="emit('goToPage', currentPage - 1)"
		>
			<IconChevronLeft />
		</button>
		<label class="pdf-page-number">
			<input
				v-model="pageInput"
				type="text"
				inputmode="numeric"
				:style="{ width: `${String(pageCount).length + 1.5}ch` }"
				:aria-label="$t('pdf.page')"
				@focus="($event.target as HTMLInputElement).select()"
				@keydown.enter.prevent="commitPageInput"
				@blur="commitPageInput"
			/>
			<span class="pdf-page-count">{{ $t('pdf.pageCount', { n: pageCount }) }}</span>
		</label>
		<button
			type="button"
			:title="$t('pdf.nextPage')"
			:aria-label="$t('pdf.nextPage')"
			:disabled="currentPage >= pageCount"
			@click="emit('goToPage', currentPage + 1)"
		>
			<IconChevronRight />
		</button>
	</div>
</template>

<script lang="ts" setup>
import { nextTick, ref, watch } from 'vue';
import IconChevronLeft from '@/assets/svg/chevron-left.svg';
import IconChevronRight from '@/assets/svg/chevron-right.svg';

const props = defineProps<{
	// 1-based
	currentPage: number;
	pageCount: number;
}>();

const emit = defineEmits<{
	goToPage: [page: number];
}>();

const pageInput = ref(String(props.currentPage));

watch(
	() => props.currentPage,
	(page) => {
		pageInput.value = String(page);
	}
);

function commitPageInput() {
	const page = Number.parseInt(pageInput.value, 10);
	if (!Number.isNaN(page)) {
		emit('goToPage', Math.min(props.pageCount, Math.max(1, page)));
	}

	// resets invalid input and input of the current page, which does not trigger the watcher, e.g. "007"
	nextTick(() => {
		pageInput.value = String(props.currentPage);
	});
}
</script>

<style scoped>
@reference '@/assets/css/tailwind.css';

.pdf-pagination {
	@apply flex items-center gap-1 p-1 rounded-full bg-M2 border border-M3 shadow-ora-shadow;

	button {
		@apply flex items-center justify-center rounded-full p-2 hover:bg-M3 disabled:opacity-40 disabled:hover:bg-transparent disabled:cursor-default;

		svg {
			@apply size-5 fill-current;
		}
	}

	.pdf-page-number {
		@apply flex items-center gap-2 text-sm;

		input {
			@apply min-w-10 rounded-full border border-M5 bg-M1 px-1.5 py-1 text-center tabular-nums focus:outline-2 focus:-outline-offset-2 focus:outline-I0 focus:border-transparent;
		}

		.pdf-page-count {
			@apply whitespace-nowrap tabular-nums pr-1;
		}
	}
}
</style>
