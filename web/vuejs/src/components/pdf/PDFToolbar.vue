<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->
<template>
	<!-- the toolbar is a grid with three columns, so the zoom controls stay centered regardless of the other groups -->
	<div class="pdf-toolbar" role="group" :aria-label="$t('pdf.toolbar')">
		<div class="pdf-toolbar-group pdf-zoom">
			<button
				type="button"
				:title="$t('pdf.zoomOut')"
				:aria-label="$t('pdf.zoomOut')"
				:disabled="disabled || zoom <= minZoom"
				@click="emit('zoomOut')"
			>
				<IconMinus />
			</button>
			<span class="pdf-zoom-level" role="status" aria-atomic="true">
				<span class="pdf-zoom-label">{{ $t('pdf.zoomLevel') }}&nbsp;</span>
				{{ Math.round(zoom * 100) }}&nbsp;%
			</span>
			<button
				type="button"
				:title="$t('pdf.zoomIn')"
				:aria-label="$t('pdf.zoomIn')"
				:disabled="disabled || zoom >= maxZoom"
				@click="emit('zoomIn')"
			>
				<IconPlus />
			</button>
			<button
				type="button"
				:title="$t('pdf.fitWidth')"
				:aria-label="$t('pdf.fitWidth')"
				:aria-pressed="fitWidth"
				:class="{ active: fitWidth }"
				:disabled="disabled"
				@click="emit('fitWidth')"
			>
				<IconFitView />
			</button>
		</div>

		<div class="pdf-toolbar-group pdf-actions">
			<button
				type="button"
				:title="$t('pdf.download')"
				:aria-label="$t('pdf.download')"
				:disabled="disabled"
				@click="emit('download')"
			>
				<IconDownload />
			</button>
		</div>
	</div>
</template>

<script lang="ts" setup>
import IconDownload from '@/assets/svg/download.svg';
import IconFitView from '@/assets/svg/fit-view.svg';
import IconMinus from '@/assets/svg/minus.svg';
import IconPlus from '@/assets/svg/plus.svg';

defineProps<{
	zoom: number;
	minZoom: number;
	maxZoom: number;
	// whether the pages are currently fitted to the available width
	fitWidth: boolean;
	// whether the controls are disabled, e.g. while no document is loaded
	disabled: boolean;
}>();

const emit = defineEmits<{
	zoomIn: [];
	zoomOut: [];
	fitWidth: [];
	download: [];
}>();
</script>

<style scoped>
@reference '@/assets/css/tailwind.css';

.pdf-toolbar {
	@apply grid grid-cols-[1fr_auto_1fr] items-center gap-2 px-2 py-1.5 border-b border-M3 bg-M2;

	.pdf-toolbar-group {
		@apply flex items-center gap-1;
	}

	.pdf-zoom {
		@apply col-start-2;
	}

	.pdf-actions {
		@apply col-start-3 justify-self-end;
	}

	.pdf-zoom-level {
		@apply relative min-w-14 text-center text-sm tabular-nums;
	}

	/*
	 * Visually hidden like sr-only, but VoiceOver adds the unclipped bounds of hidden text to the focus ring. With
	 * sr-only, the text overflows the zoom level, so it is anchored inside it and kept tiny instead.
	 */
	.pdf-zoom-label {
		@apply absolute top-0 left-0 size-0 overflow-hidden whitespace-nowrap text-[0px] leading-none;
		clip-path: inset(50%);
	}

	button {
		@apply flex items-center justify-center rounded-lg p-2 hover:bg-M3 disabled:opacity-40 disabled:hover:bg-transparent disabled:cursor-default;

		&.active {
			@apply text-I0;
		}

		svg {
			@apply size-5 fill-current;
		}
	}
}
</style>
