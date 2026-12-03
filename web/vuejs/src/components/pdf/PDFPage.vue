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
		:style="{ 'width': `${width}px`, 'height': `${height}px`, '--total-scale-factor': scale }"
		:data-page-index="index"
		role="group"
		:aria-label="`${$t('pdf.page')} ${index + 1}`"
	>
		<div ref="canvasContainer" class="pdf-page-canvas" aria-hidden="true" />
		<!-- transparent text on top of the canvas, which makes the content accessible to screen readers and selectable -->
		<div ref="textLayerContainer" class="pdf-text-layer" />
	</div>
</template>

<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { type PDFPageProxy, type RenderTask, TextLayer } from 'pdfjs-dist';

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
const textLayerContainer = ref<HTMLElement>();

const viewport = computed(() => props.page.getViewport({ scale: props.scale }));
const width = computed(() => Math.floor(viewport.value.width));
const height = computed(() => Math.floor(viewport.value.height));

let renderTask: RenderTask | undefined;
let renderedScale = 0;
let rerenderTimer: number | undefined;
let textLayer: TextLayer | undefined;

/**
 * Renders the text of the page. Unlike the canvas, the text is rendered for all pages and kept, otherwise screen
 * readers could not read beyond the pages near the visible area. The text scales with --total-scale-factor, so it
 * needs no re-rendering when zooming.
 */
async function renderTextLayer() {
	const container = textLayerContainer.value;
	if (!container) return;

	cancelTextLayer();
	const layer = new TextLayer({
		textContentSource: props.page.streamTextContent({ includeMarkedContent: true, disableNormalization: true }),
		container,
		viewport: props.page.getViewport({ scale: 1 }),
	});
	textLayer = layer;

	try {
		await layer.render();
	} catch {
		// cancelled or failed, the page remains readable as image only
	} finally {
		if (textLayer === layer) textLayer = undefined;
	}
}

function cancelTextLayer() {
	textLayer?.cancel();
	textLayer = undefined;
	textLayerContainer.value?.replaceChildren();
}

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
		renderTextLayer();
	}
);

onMounted(() => {
	render();
	renderTextLayer();
});

onBeforeUnmount(() => {
	cancelRender();
	releaseCanvas();
	cancelTextLayer();
});
</script>

<style scoped>
@reference '@/assets/css/tailwind.css';

.pdf-page {
	@apply relative shrink-0 bg-white shadow-ora-shadow rounded-sm overflow-hidden;
	/* pdf.js sizes the text layer with round(), these variables make it round to whole pixels like the page */
	--scale-round-x: 1px;
	--scale-round-y: 1px;

	.pdf-page-canvas {
		@apply absolute inset-0;
	}
}

/*
	The following rules are not nested, because Vue generates broken selectors for :deep() inside nested rules.
	The rules for the text layer are adopted from pdf.js (web/pdf_viewer.css), which positions the spans by percentages
	and sizes them by the CSS variables.
*/
.pdf-page-canvas :deep(canvas) {
	@apply block size-full;
}

.pdf-text-layer {
	--min-font-size: 1;
	--text-scale-factor: calc(var(--total-scale-factor) * var(--min-font-size));
	--min-font-size-inv: calc(1 / var(--min-font-size));
	position: absolute;
	inset: 0;
	overflow: clip;
	line-height: 1;
	text-align: initial;
	letter-spacing: normal;
	word-spacing: normal;
	text-size-adjust: none;
	forced-color-adjust: none;
	transform-origin: 0 0;
	color-scheme: only light;
	caret-color: CanvasText;
}

.pdf-text-layer :deep(:is(span, br)) {
	position: absolute;
	color: transparent;
	white-space: pre;
	cursor: text;
	transform-origin: 0% 0%;
	user-select: text;
}

.pdf-text-layer :deep(> :not(.markedContent)),
.pdf-text-layer :deep(.markedContent span:not(.markedContent)) {
	--font-height: 0;
	--scale-x: 1;
	--rotate: 0deg;
	z-index: 1;
	font-size: calc(var(--text-scale-factor) * var(--font-height));
	transform: rotate(var(--rotate)) scaleX(var(--scale-x)) scale(var(--min-font-size-inv));
}

.pdf-text-layer :deep(.markedContent) {
	display: contents;
}

.pdf-text-layer :deep(::selection) {
	background: color-mix(in srgb, AccentColor, transparent 50%);
	color: transparent;
}
</style>
