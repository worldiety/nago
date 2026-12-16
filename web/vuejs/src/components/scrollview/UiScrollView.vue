<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<template v-if="props.ui.iv">
	<!-- UiScrollView -->
	<div
		class="scroll-view"
		:class="{ horizontal: ui.axis === ScrollViewAxisValues.ScrollViewAxisHorizontal }"
		:style="styles"
	>
		<div
			ref="outer"
			class="container-outer"
			:class="classes"
			@scroll="onScroll"
			@wheel.passive="releaseTarget"
			@touchstart.passive="releaseTarget"
			@pointerdown="releaseTarget"
			@keydown="releaseTarget"
		>
			<div ref="inner" :style="innerStyles">
				<UiGeneric v-if="ui.content" :ui="ui.content" />
			</div>
		</div>
		<div v-if="askForScroll && wantToScroll && !scrolling && contentChanged" class="scroll-action">
			<button type="button" class="button-primary" @click="scroll(true)">
				<IconArrowDown />
				<span>
					{{ ui.scrollButtonLabel }}
				</span>
				<IconArrowDown />
			</button>
		</div>
	</div>
</template>
<script lang="ts" setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import UiGeneric from '@/components/UiGeneric.vue';
import { borderCSS } from '@/components/shared/border';
import { colorValue } from '@/components/shared/colors';
import { frameCSS } from '@/components/shared/frame';
import { paddingCSS } from '@/components/shared/padding';
import { positionCSS } from '@/components/shared/position';
import { alignDelta, isWithin, nearestDelta } from '@/components/scrollview/scrollTarget';
import {
	ScrollAlignmentValues,
	ScrollAnimationValues,
	ScrollBehaviorValues,
	ScrollView,
	ScrollViewAxisValues,
} from '@/shared/proto/nprotoc_gen';
import IconArrowDown from '@/assets/svg/arrow-down.svg';

const props = defineProps<{
	ui: ScrollView;
}>();

const SCROLL_TRESHOLD = 8;

// HOLD_MILLIS is how long changes of the content still belong to the first display, see holdTarget.
const HOLD_MILLIS = 2000;

const outer = ref<HTMLDivElement>();
const inner = ref<HTMLDivElement>();

const contentChanged = ref(false);
const contentObserver = new MutationObserver(onContentMutated);
const sizeObserver = new ResizeObserver(holdTarget);
const wantToScroll = ref(false);
const askForScroll = ref(props.ui.scrollBehavior !== ScrollBehaviorValues.ScrollBehaviorAlways);
const scrolling = ref<any>();

// holding is true from the first display until the target is released, see holdTarget. heldTarget is the target with
// which the scroll view appeared and heldSince the time at which it was shown first.
let holding = false;
let heldTarget: string | undefined;
let heldSince: number | undefined;

// targetChanged is true, if the next scroll goes to another target than the one before, see onTargetChanged.
let targetChanged = false;

const styles = computed<string>(() => {
	let styles = borderCSS(props.ui.border);
	styles.push(...frameCSS(props.ui.frame));
	if (props.ui.backgroundColor) {
		styles.push(`background-color: ${colorValue(props.ui.backgroundColor)}`);
	}

	styles.push(...positionCSS(props.ui.position));
	styles.push(...borderCSS(props.ui.border));
	styles.push(...paddingCSS(props.ui.padding));

	return styles.join(';');
});

const classes = computed<string>(() => {
	const css: string[] = [];

	// note, that we defined its style in scrollbars.css
	switch (props.ui.axis) {
		case ScrollViewAxisValues.ScrollViewAxisHorizontal:
			css.push('overflow-x-auto', 'overflow-y-hidden');
			break;
		case ScrollViewAxisValues.ScrollViewAxisBoth:
			css.push('overflow-x-auto', 'overflow-y-auto');
			break;
		default:
			css.push('overflow-y-auto', 'overflow-x-hidden');
			break;
	}

	return css.join(' ');
});

const innerStyles = computed<string>(() => {
	const css: string[] = []; //borderCSS(props.ui.border);

	switch (props.ui.axis) {
		case ScrollViewAxisValues.ScrollViewAxisHorizontal:
			css.push('min-width: max-content');
			break;
		default:
			css.push('height: max-content');
			break;
	}

	return css.join(';');
});

function onScroll(): void {
	if (scrolling.value) clearTimeout(scrolling.value);
	scrolling.value = setTimeout(() => {
		clearTimeout(scrolling.value);
		scrolling.value = false;
	}, 100);

	calcWantToScroll();
	if (!wantToScroll.value) contentChanged.value = false;
}

function findTarget(): Element | null {
	if (!props.ui.scrollIntoView || !outer.value) return null;
	return outer.value.querySelector(`#${props.ui.scrollIntoView}`);
}

function isVertical(): boolean {
	return !props.ui.axis || props.ui.axis === ScrollViewAxisValues.ScrollViewAxisVertical;
}

// isAlways tells if the scroll view follows its target without regard to what the user looks at.
function isAlways(): boolean {
	return !props.ui.scrollBehavior || props.ui.scrollBehavior === ScrollBehaviorValues.ScrollBehaviorAlways;
}

function calcWantToScroll(): void {
	const scrollTo = findTarget();
	if (!scrollTo || !outer.value) {
		wantToScroll.value = false;
		return;
	}

	const alignStart = props.ui.scrollAlignment === ScrollAlignmentValues.ScrollAlignmentStart;

	if (!props.ui.axis || props.ui.axis === ScrollViewAxisValues.ScrollViewAxisVertical) {
		if (isAtScrollEnd()) {
			wantToScroll.value = false;
			return;
		}

		const containerEdge = alignStart
			? outer.value.getBoundingClientRect().top
			: outer.value.getBoundingClientRect().bottom;
		const scrollToEdge = alignStart
			? scrollTo.getBoundingClientRect().top
			: scrollTo.getBoundingClientRect().bottom;
		wantToScroll.value = scrollToEdge - containerEdge > SCROLL_TRESHOLD;
		return;
	}

	if (props.ui.axis === ScrollViewAxisValues.ScrollViewAxisHorizontal) {
		if (isAtScrollEnd()) {
			wantToScroll.value = false;
			return;
		}

		const containerEdge = alignStart
			? outer.value.getBoundingClientRect().left
			: outer.value.getBoundingClientRect().right;
		const scrollToEdge = alignStart
			? scrollTo.getBoundingClientRect().left
			: scrollTo.getBoundingClientRect().right;
		wantToScroll.value = scrollToEdge - containerEdge > SCROLL_TRESHOLD;
		return;
	}

	wantToScroll.value = false;
}

function isAtScrollEnd(): boolean {
	if (!outer.value) return false;

	if (!props.ui.axis || props.ui.axis === ScrollViewAxisValues.ScrollViewAxisVertical) {
		return outer.value.scrollHeight - (outer.value.scrollTop + outer.value.clientHeight) <= SCROLL_TRESHOLD;
	}

	if (props.ui.axis === ScrollViewAxisValues.ScrollViewAxisHorizontal) {
		return outer.value.scrollWidth - (outer.value.scrollLeft + outer.value.clientWidth) <= SCROLL_TRESHOLD;
	}

	return true;
}

function scroll(force?: boolean): void {
	if (!props.ui.scrollIntoView) return;

	if (holding && !force) {
		const firstDisplay = heldSince === undefined || performance.now() - heldSince < HOLD_MILLIS;
		if (firstDisplay && staysAtTarget()) {
			targetChanged = false;
			nextTick(holdTarget);
			return;
		}

		releaseTarget();
	}

	const scrollNow =
		force || isAlways() || (props.ui.scrollBehavior === ScrollBehaviorValues.ScrollBehaviorAuto && isAtScrollEnd());
	if (!scrollNow) return;

	nextTick(() => {
		const anyDirection = targetChanged;
		targetChanged = false;

		const child = findTarget();
		if (!child || !outer.value) return;

		// a target which is already before the visible area stays there, unless it is a new one
		if (!anyDirection) {
			if (isVertical()) {
				if (child.getBoundingClientRect().top < outer.value.getBoundingClientRect().top) return;
			} else {
				if (child.getBoundingClientRect().left < outer.value.getBoundingClientRect().left) return;
			}
		}

		scrollToTarget(child, props.ui.scrollAnimation !== ScrollAnimationValues.Instant);
	});
}

// scrollToTarget scrolls the own container to the target, but neither a container around it nor the page.
function scrollToTarget(child: Element, smooth: boolean): void {
	const container = outer.value;
	if (!container) return;

	const box = container.getBoundingClientRect();
	const target = child.getBoundingClientRect();
	const alignStart = props.ui.scrollAlignment === ScrollAlignmentValues.ScrollAlignmentStart;

	// the client size excludes the scrollbars
	const left = box.left + container.clientLeft;
	const top = box.top + container.clientTop;
	const horizontal = [
		{ start: left, end: left + container.clientWidth },
		{ start: target.left, end: target.right },
	] as const;
	const vertical = [
		{ start: top, end: top + container.clientHeight },
		{ start: target.top, end: target.bottom },
	] as const;

	const delta = { left: 0, top: 0 };
	switch (props.ui.axis) {
		case ScrollViewAxisValues.ScrollViewAxisHorizontal:
			// a bar does not move below the finger, if the target, e.g. a clicked tab, is visible anyway
			if (holding || !isWithin(...horizontal)) delta.left = alignDelta(...horizontal, alignStart);
			break;
		case ScrollViewAxisValues.ScrollViewAxisBoth:
			delta.left = nearestDelta(...horizontal);
			delta.top = alignDelta(...vertical, alignStart);
			break;
		default:
			delta.top = alignDelta(...vertical, alignStart);
	}

	if (!delta.left && !delta.top) return;
	container.scrollBy({ ...delta, behavior: smooth ? 'smooth' : 'auto' });
}

// holdTarget shows the target of a scroll view which just appeared, independent of the scroll behavior, which is about
// later changes. The content usually still grows at first, because components, images or fonts are loaded on demand,
// which may take long. Thus, the scroll view stays at the target until the user takes over, until the backend changes
// the content after HOLD_MILLIS or until it sets another target.
function holdTarget(): void {
	if (!holding) return;

	if (!staysAtTarget()) {
		releaseTarget();
		return;
	}

	const child = findTarget();
	if (!child) return;

	heldSince ??= performance.now();
	scrollToTarget(child, false);
}

// staysAtTarget tells if the target is still the one of the first display. Another one is a later change, about which the
// scroll behavior decides, e.g. a chat which appeared at a certain message keeps showing it, if its end becomes the
// target.
function staysAtTarget(): boolean {
	return isAlways() || props.ui.scrollIntoView === heldTarget;
}

function releaseTarget(): void {
	if (!holding) return;

	holding = false;
	sizeObserver.disconnect();
}

function onContentMutated(): void {
	holdTarget();
	calcWantToScroll();
}

function observeContent(): void {
	if (!outer.value) return;
	contentObserver.observe(outer.value, { childList: true, subtree: true });
}

function onContentChanged(): void {
	if (props.ui.listLength) return;

	contentChanged.value = true;
	scroll();
}

function onListLengthChanged(): void {
	if (!props.ui.listLength) return;

	contentChanged.value = true;
	scroll();
}

// onTargetChanged follows another target also backwards, e.g. to the active tab of a bar. This component may outlive a
// navigation to another page, so this is not necessarily a first display.
function onTargetChanged(): void {
	if (!isAlways()) return;

	targetChanged = true;
	scroll();
}

watch(() => props.ui.content, onContentChanged, { deep: true });
watch(() => props.ui.listLength, onListLengthChanged);
watch(() => props.ui.scrollIntoView, onTargetChanged);

onMounted(() => {
	heldTarget = props.ui.scrollIntoView;
	holding = !!heldTarget;
	if (holding && outer.value && inner.value) {
		sizeObserver.observe(outer.value);
		sizeObserver.observe(inner.value);
		holdTarget();
	}

	calcWantToScroll();
	observeContent();
});

onUnmounted(() => {
	releaseTarget();
	contentObserver.disconnect();
});

// note that we need the max-content hack, otherwise we get layout bugs at least for horizontal areas
</script>
<style scoped>
@reference '@/assets/css/tailwind.css';
.scroll-view {
	@apply relative flex min-h-0 max-h-full overflow-clip;

	.container-outer {
		@apply flex-1 min-h-0 max-h-full;
	}

	.scroll-action {
		@apply absolute left-0 bottom-0 w-full px-8 pb-3 flex justify-center;

		button {
			@apply flex justify-center items-center gap-4;

			svg {
				@apply size-3;
			}
		}
	}

	&.horizontal {
		.scroll-action {
			@apply w-max h-fit left-auto right-0 top-1/2 translate-x-1/2 -translate-y-full origin-bottom -rotate-90;
		}
	}
}
</style>
