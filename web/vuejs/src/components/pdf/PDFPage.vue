<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->
<template>
	<div
		ref="pageElement"
		class="pdf-page"
		:style="{ width: `${width}px`, height: `${height}px` }"
		:data-page-index="index"
		role="img"
		:aria-label="`${$t('pdf.page')} ${index + 1}`"
	>
		<div ref="canvasContainer" class="pdf-page-canvas" />
	</div>
</template>

<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import type { PDFPageProxy, RenderTask } from 'pdfjs-dist';

const props = defineProps<{
	page: PDFPageProxy;
	index: number;
	// CSS pixels per PDF point
	scale: number;
	// whether the page is in or near the visible area and therefore needs to be rendered
	visible: boolean;
}>();

// a canvas must not exceed this amount of pixels, otherwise some browsers fail to draw it
const maxCanvasPixels = 16_777_216;
// re-rendering on every zoom step while zooming continuously is wasteful, the stretched canvas is shown meanwhile
const rerenderDelay = 150;

const pageElement = ref<HTMLElement>();
const canvasContainer = ref<HTMLElement>();

const viewport = computed(() => props.page.getViewport({ scale: props.scale }));
const width = computed(() => Math.floor(viewport.value.width));
const height = computed(() => Math.floor(viewport.value.height));

let renderTask: RenderTask | undefined;
let renderedScale = 0;
let rerenderTimer: number | undefined;

async function render() {
	if (!canvasContainer.value || !props.visible) return;

	cancelRender();
	const scale = props.scale;
	const pageViewport = props.page.getViewport({ scale });

	let outputScale = window.devicePixelRatio || 1;
	const pixels = pageViewport.width * pageViewport.height * outputScale * outputScale;
	if (pixels > maxCanvasPixels) {
		outputScale = Math.sqrt(maxCanvasPixels / (pageViewport.width * pageViewport.height));
	}

	// rendering into a detached canvas keeps the previous rendering visible until the new one is complete
	const canvas = document.createElement('canvas');
	canvas.width = Math.floor(pageViewport.width * outputScale);
	canvas.height = Math.floor(pageViewport.height * outputScale);

	const task = props.page.render({
		canvas,
		viewport: pageViewport,
		transform: outputScale !== 1 ? [outputScale, 0, 0, outputScale, 0, 0] : undefined,
	});
	renderTask = task;

	try {
		await task.promise;
	} catch {
		// cancelled or failed, the next render attempt replaces the canvas anyway
		return;
	} finally {
		if (renderTask === task) renderTask = undefined;
	}

	if (!canvasContainer.value || !props.visible) return;
	releaseCanvas();
	canvasContainer.value.appendChild(canvas);
	renderedScale = scale;
}

function cancelRender() {
	renderTask?.cancel();
	renderTask = undefined;
	window.clearTimeout(rerenderTimer);
}

function releaseCanvas() {
	canvasContainer.value?.querySelectorAll('canvas').forEach((canvas) => {
		// shrinking the canvas frees its memory immediately, which matters for documents with many pages
		canvas.width = 0;
		canvas.height = 0;
		canvas.remove();
	});
}

watch(
	() => props.visible,
	(visible) => {
		if (visible) {
			if (renderedScale !== props.scale) render();
		} else {
			cancelRender();
			releaseCanvas();
			renderedScale = 0;
		}
	}
);

watch(
	() => props.scale,
	() => {
		if (!props.visible) return;
		window.clearTimeout(rerenderTimer);
		rerenderTimer = window.setTimeout(render, renderedScale === 0 ? 0 : rerenderDelay);
	}
);

watch(
	() => props.page,
	() => {
		renderedScale = 0;
		render();
	}
);

onMounted(render);

onBeforeUnmount(() => {
	cancelRender();
	releaseCanvas();
});
</script>

<style scoped>
@reference '@/assets/css/tailwind.css';

.pdf-page {
	@apply relative shrink-0 bg-white shadow-ora-shadow rounded-sm overflow-hidden;

	.pdf-page-canvas {
		@apply absolute inset-0;
	}
}

/* not nested, because Vue generates a broken selector for :deep() inside nested rules */
.pdf-page-canvas :deep(canvas) {
	@apply block size-full;
}
</style>
