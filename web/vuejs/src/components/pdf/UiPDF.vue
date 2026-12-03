<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->
<template>
	<div class="ui-pdf" :style="frameStyles" @keydown="onKeyDown">
		<PDFToolbar
			:zoom="zoom"
			:min-zoom="minZoom"
			:max-zoom="maxZoom"
			:fit-width="zoomMode === 'fitWidth'"
			:disabled="!pdfDocument"
			@zoom-in="zoomIn"
			@zoom-out="zoomOut"
			@fit-width="setZoomMode('fitWidth')"
			@download="download"
		/>

		<div class="pdf-body">
			<!--
				the pagination floats above the bottom of the document, but precedes it in the DOM, so that keyboard and
				screen reader users reach all controls of the viewer before the document
			-->
			<PDFPagination
				v-if="pdfDocument && pageCount > 1"
				:current-page="currentPage"
				:page-count="pageCount"
				@go-to-page="goToPage"
			/>

			<div
				ref="scroller"
				class="pdf-scroller"
				:class="{ 'with-pagination': pageCount > 1 }"
				tabindex="0"
				role="region"
				:aria-label="$t('pdf.document')"
				@scroll.passive="onScroll"
				@wheel="onWheel"
			>
				<div v-if="state === 'loading'" class="pdf-status">
					<LoadingAnimation class="pdf-status-icon" />
					<span>{{ $t('pdf.loading') }}</span>
				</div>
				<div v-else-if="state === 'error'" class="pdf-status" role="alert">
					<IconAlert class="pdf-status-icon" />
					<span>{{ $t('pdf.loadError') }}</span>
				</div>
				<div v-else class="pdf-pages">
					<PDFPage
						v-for="(page, index) in pages"
						:key="index"
						:page="page"
						:index="index"
						:scale="scale"
						:visible="visiblePages.has(index)"
					/>
				</div>
			</div>
		</div>
	</div>
</template>

<script lang="ts" setup>
import { computed, markRaw, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue';
import {
	GlobalWorkerOptions,
	type PDFDocumentLoadingTask,
	type PDFDocumentProxy,
	type PDFPageProxy,
	PixelsPerInch,
	getDocument,
	getPdfFilenameFromUrl,
} from 'pdfjs-dist';
import workerSrc from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import IconAlert from '@/assets/svg/alert.svg';
import PDFPage from '@/components/pdf/PDFPage.vue';
import PDFPagination from '@/components/pdf/PDFPagination.vue';
import PDFToolbar from '@/components/pdf/PDFToolbar.vue';
import { frameCSS } from '@/components/shared/frame';
import LoadingAnimation from '@/components/shared/LoadingAnimation.vue';
import { PDF } from '@/shared/proto/nprotoc_gen';

GlobalWorkerOptions.workerSrc = workerSrc;

const props = defineProps<{
	ui: PDF;
}>();

type ZoomMode = 'auto' | 'fitWidth' | 'manual';

const zoomSteps = [0.25, 0.33, 0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3, 4, 5];
const minZoom = zoomSteps[0];
const maxZoom = zoomSteps[zoomSteps.length - 1];
// 'auto' fits the page width, but does not enlarge the pages beyond this zoom
const maxAutoZoom = 1.25;
// the padding around the pages, see .pdf-pages
const pagesPadding = 16;

const scroller = ref<HTMLElement>();
const state = ref<'loading' | 'ready' | 'error'>('loading');
const pdfDocument = shallowRef<PDFDocumentProxy>();
const pages = shallowRef<PDFPageProxy[]>([]);
const visiblePages = reactive(new Set<number>());
const currentPage = ref(1);
const zoomMode = ref<ZoomMode>('auto');
const zoom = ref(1);

const pageCount = computed(() => pages.value.length);
// pdf.js measures in points, a zoom of 100 % shows the page in its physical size
const scale = computed(() => zoom.value * PixelsPerInch.PDF_TO_CSS_UNITS);

const frameStyles = computed<string>(() => frameCSS(props.ui.frame).join(';'));

let loadingTask: PDFDocumentLoadingTask | undefined;
let intersectionObserver: IntersectionObserver | undefined;
let resizeObserver: ResizeObserver | undefined;
let scrollFrame = 0;
let ignoreScrollUntil = 0;

async function load(src: string | undefined) {
	await unload();
	state.value = 'loading';
	currentPage.value = 1;
	zoomMode.value = 'auto';

	if (!src) {
		state.value = 'error';
		return;
	}

	const task = getDocument({ url: src });
	loadingTask = task;

	try {
		const doc = await task.promise;
		const loadedPages = await Promise.all(
			Array.from({ length: doc.numPages }, (_, i) => doc.getPage(i + 1).then((page) => markRaw(page)))
		);
		if (loadingTask !== task) return;

		pdfDocument.value = markRaw(doc);
		pages.value = loadedPages;
		applyZoomMode();
		state.value = 'ready';

		await nextTick();
		observePages();
	} catch (e) {
		if (loadingTask !== task) return;
		console.error('failed to load PDF', src, e);
		state.value = 'error';
	}
}

async function unload() {
	intersectionObserver?.disconnect();
	visiblePages.clear();
	pages.value = [];
	pdfDocument.value = undefined;
	const task = loadingTask;
	loadingTask = undefined;
	await task?.destroy();
}

function observePages() {
	intersectionObserver?.disconnect();
	if (!scroller.value) return;

	intersectionObserver = new IntersectionObserver(
		(entries) => {
			for (const entry of entries) {
				const index = Number((entry.target as HTMLElement).dataset.pageIndex);
				if (entry.isIntersecting) visiblePages.add(index);
				else visiblePages.delete(index);
			}
		},
		// renders the pages one viewport ahead, so that they are ready when scrolled into view
		{ root: scroller.value, rootMargin: '100% 0px' }
	);
	pageElements().forEach((element) => intersectionObserver!.observe(element));
}

function pageElements(): HTMLElement[] {
	return Array.from(scroller.value?.querySelectorAll<HTMLElement>('[data-page-index]') ?? []);
}

function fitWidthZoom(): number {
	if (!scroller.value || pages.value.length === 0) return 1;

	const maxPageWidth = Math.max(...pages.value.map((page) => page.getViewport({ scale: 1 }).width));
	const availableWidth = scroller.value.clientWidth - 2 * pagesPadding;

	return clampZoom(availableWidth / (maxPageWidth * PixelsPerInch.PDF_TO_CSS_UNITS));
}

function clampZoom(value: number): number {
	return Math.min(maxZoom, Math.max(minZoom, value));
}

function applyZoomMode() {
	switch (zoomMode.value) {
		case 'auto':
			setZoom(Math.min(maxAutoZoom, fitWidthZoom()));
			break;
		case 'fitWidth':
			setZoom(fitWidthZoom());
			break;
	}
}

function setZoomMode(mode: ZoomMode) {
	zoomMode.value = mode;
	applyZoomMode();
}

/**
 * Changes the zoom and keeps the point of the document at the given position of the scroller in place.
 * Without a position, the center of the scroller is kept in place.
 */
function setZoom(value: number, anchorX?: number, anchorY?: number) {
	const newZoom = clampZoom(value);
	const el = scroller.value;
	if (newZoom === zoom.value) return;
	if (!el || pages.value.length === 0) {
		zoom.value = newZoom;
		return;
	}

	const x = anchorX ?? el.clientWidth / 2;
	const y = anchorY ?? el.clientHeight / 2;
	const contentY = el.scrollTop + y;
	const relativeX = el.scrollWidth > 0 ? (el.scrollLeft + x) / el.scrollWidth : 0;

	const elements = pageElements();
	const anchorPage = elements.find((page) => page.offsetTop + page.offsetHeight >= contentY) ?? elements.at(-1);
	const pageFraction = anchorPage ? (contentY - anchorPage.offsetTop) / anchorPage.offsetHeight : 0;

	zoom.value = newZoom;

	nextTick(() => {
		if (anchorPage) {
			el.scrollTop = anchorPage.offsetTop + pageFraction * anchorPage.offsetHeight - y;
		}
		el.scrollLeft = relativeX * el.scrollWidth - x;
	});
}

function zoomIn() {
	zoomMode.value = 'manual';
	setZoom(zoomSteps.find((step) => step > zoom.value + 0.001) ?? maxZoom);
}

function zoomOut() {
	zoomMode.value = 'manual';
	setZoom([...zoomSteps].reverse().find((step) => step < zoom.value - 0.001) ?? minZoom);
}

function onWheel(event: WheelEvent) {
	// pinch gestures on touchpads are reported as wheel events with the ctrl key
	if (!event.ctrlKey && !event.metaKey) return;
	if (!pdfDocument.value || !scroller.value) return;

	event.preventDefault();
	const delta = Math.max(
		-50,
		Math.min(50, event.deltaMode === WheelEvent.DOM_DELTA_LINE ? event.deltaY * 16 : event.deltaY)
	);
	const rect = scroller.value.getBoundingClientRect();
	zoomMode.value = 'manual';
	setZoom(zoom.value * Math.exp(-delta * 0.005), event.clientX - rect.left, event.clientY - rect.top);
}

function onKeyDown(event: KeyboardEvent) {
	if (!(event.ctrlKey || event.metaKey) || !pdfDocument.value) return;

	switch (event.key) {
		case '+':
		case '=':
			event.preventDefault();
			zoomIn();
			break;
		case '-':
			event.preventDefault();
			zoomOut();
			break;
		case '0':
			event.preventDefault();
			setZoomMode('auto');
			break;
	}
}

function onScroll() {
	if (scrollFrame) return;
	scrollFrame = requestAnimationFrame(() => {
		scrollFrame = 0;
		updateCurrentPage();
	});
}

function updateCurrentPage() {
	const el = scroller.value;
	if (!el || performance.now() < ignoreScrollUntil) return;

	const elements = pageElements();
	if (elements.length === 0) return;

	let page = 1;
	if (el.scrollTop + el.clientHeight >= el.scrollHeight - 1) {
		page = elements.length;
	} else {
		// the page which covers the upper third of the scroller is the current one
		const threshold = el.scrollTop + el.clientHeight / 3;
		for (let i = 0; i < elements.length; i++) {
			if (elements[i].offsetTop <= threshold) page = i + 1;
			else break;
		}
	}

	currentPage.value = page;
}

function goToPage(page: number) {
	const el = scroller.value;
	const elements = pageElements();
	if (!el || elements.length === 0) return;

	const target = Math.min(elements.length, Math.max(1, Math.round(page)));
	el.scrollTop = elements[target - 1].offsetTop - pagesPadding;
	currentPage.value = target;
	// the scroll event caused by navigating must not override the page, e.g. when the last pages fit on the screen
	ignoreScrollUntil = performance.now() + 100;
}

async function download() {
	const doc = pdfDocument.value;
	if (!doc) return;

	const [data, metadata] = await Promise.all([
		doc.getData(),
		// contentDispositionFilename is provided at runtime but missing in the type declarations of pdf.js
		(doc.getMetadata() as Promise<{ contentDispositionFilename?: string | null }>).catch(() => undefined),
	]);
	const filename = metadata?.contentDispositionFilename || getPdfFilenameFromUrl(props.ui.src ?? '', 'document.pdf');
	const url = URL.createObjectURL(new Blob([new Uint8Array(data)], { type: 'application/pdf' }));

	const link = document.createElement('a');
	link.href = url;
	link.download = filename;
	link.click();
	setTimeout(() => URL.revokeObjectURL(url), 1000);
}

watch(
	() => props.ui.src,
	(src) => load(src)
);

onMounted(() => {
	if (scroller.value) {
		let lastWidth = scroller.value.clientWidth;
		resizeObserver = new ResizeObserver(() => {
			const width = scroller.value?.clientWidth ?? 0;
			if (width === lastWidth) return;
			lastWidth = width;
			applyZoomMode();
		});
		resizeObserver.observe(scroller.value);
	}

	load(props.ui.src);
});

onBeforeUnmount(() => {
	resizeObserver?.disconnect();
	cancelAnimationFrame(scrollFrame);
	unload();
});
</script>

<style scoped>
@reference '@/assets/css/tailwind.css';

.ui-pdf {
	@apply flex flex-col w-full h-[40rem] rounded-2xl overflow-hidden bg-M2 border border-M3;

	.pdf-body {
		@apply relative flex-1 min-h-0;
	}

	/* the pagination floats above the bottom of the document, the class is set by its root element */
	.pdf-pagination {
		@apply absolute bottom-4 left-1/2 -translate-x-1/2 z-10;
	}

	.pdf-scroller {
		@apply relative size-full overflow-auto bg-M3;

		&:focus-visible {
			@apply rounded-none;
		}

		/* the last page can be scrolled above the floating pagination */
		&.with-pagination .pdf-pages {
			@apply pb-20;
		}
	}

	.pdf-pages {
		/* w-max lets wide pages overflow to both sides, min-w-full centers narrow pages */
		@apply flex flex-col items-center gap-4 p-4 w-max min-w-full;
	}

	.pdf-status {
		@apply flex flex-col items-center justify-center gap-3 h-full p-4 text-sm text-center;

		.pdf-status-icon {
			@apply size-8 fill-current;
		}
	}
}
</style>
