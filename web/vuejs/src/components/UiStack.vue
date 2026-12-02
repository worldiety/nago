<!--
 Copyright (c) 2025 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed } from 'vue';
import UiGeneric from '@/components/UiGeneric.vue';
import { backgroundCSS } from '@/components/shared/background';
import { borderCSS } from '@/components/shared/border';
import { colorValue } from '@/components/shared/colors';
import { fontCSS } from '@/components/shared/font';
import { frameCSS } from '@/components/shared/frame';
import { cssLengthValue } from '@/components/shared/length';
import { paddingCSS } from '@/components/shared/padding';
import { positionCSS } from '@/components/shared/position';
import { transformationCSS } from '@/components/shared/transformation';
import { handlesKeysItself, isForwardedLabelClick } from '@/components/shared/stackActivation';
import { randomStr } from '@/components/shared/util';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID, routeLinkClick } from '@/eventhandling';
import { CssClasses } from '@/shared/cssClasses';
import { Accessible, Stack } from '@/shared/proto/nprotoc_gen';
import {
	AlignmentValues,
	AnimationValues,
	FunctionCallRequested,
	Img,
	OrientationValues,
	StylePresetValues,
} from '@/shared/proto/nprotoc_gen';
import { outlineCSS } from '@/components/shared/outline';

const props = defineProps<{
	ui: Stack;
}>();

const fallbackId = randomStr(16);
const id = computed(() => props.ui.id || fallbackId);

const serviceAdapter = useServiceAdapter();

const isDiv = computed<boolean>(() => {
	return (
		!isA.value &&
		(props.ui.stylePreset === StylePresetValues.StyleNone || props.ui.stylePreset === undefined) &&
		!props.ui.invisible
	);
});

const isButton = computed<boolean>(() => {
	return (
		!isA.value &&
		props.ui.stylePreset !== StylePresetValues.StyleNone &&
		props.ui.stylePreset !== undefined &&
		(props.ui.invisible === undefined || !props.ui.invisible)
	);
});

const isA = computed<boolean>(() => {
	return props.ui.orientation === OrientationValues.Horizontal && !!props.ui.url;
});

// focusable stacks take part in the tab order (tabindex 0). All other stacks carry no tabindex at all, also those
// with a border or outline for the focus within (border.focusWithin, outline.focusWithin), which follows the
// focus of an element inside:
// a tabindex of -1 would still make them focusable for the accessibility tree, and Firefox (141 and
// later) walks all focusable ancestors of every focusable element to inherit the disabled state,
// recursively, which costs 2^depth for nested stacks and freezes the tab from about 20 levels on.
const focusable = computed<boolean>(
	() =>
		!!props.ui.action ||
		!!props.ui.border?.focused ||
		!!props.ui.outline?.focused ||
		!!props.ui.backgroundColorStates?.focus
);

const classes = computed<string>(() => {
	const classes = ['inline-flex'];
	if (props.ui.orientation === OrientationValues.Vertical) classes.push('flex-col');
	if (!props.ui.noClip && !isButton.value && !isA.value) classes.push('overflow-clip');
	else classes.push('overflow-visible');
	if (props.ui.action) classes.push('cursor-pointer');
	if (props.ui.orientation === OrientationValues.Horizontal && props.ui.wrap) classes.push('flex-wrap');
	classes.push(defaultClass.value);
	if (activeClass.value) {
		classes.push(activeClass.value);
		classes.push('custom-active');
	}
	if (focusClass.value) {
		classes.push(focusClass.value);
		classes.push('custom-focus');
	}
	if (focusWithinClass.value) classes.push(focusWithinClass.value);
	if (hoverClass.value) {
		classes.push(hoverClass.value);
		classes.push('custom-hover');
	}
	classes.push(...getAlignmentClasses());
	classes.push(...getPresetClasses());

	const animationClass = getAnimationClass();
	if (animationClass) classes.push(animationClass);

	return classes.join(' ');
});

const activeClass = computed<string | undefined>(() => {
	const styles: string[] = [];
	if (props.ui.border?.active) styles.push(...borderCSS(props.ui.border.active));
	if (props.ui.outline?.active) styles.push(...outlineCSS(props.ui.outline.active));
	if (props.ui.backgroundColorStates?.pressed)
		styles.push(`background-color: ${colorValue(props.ui.backgroundColorStates.pressed)}`);

	if (!styles.length) return;
	return CssClasses.getOrCreate(styles, 'active');
});

const defaultClass = computed<string>(() => {
	const styles = frameCSS(props.ui.frame);
	styles.push(...borderCSS(props.ui.border?.initial));
	styles.push(...outlineCSS(props.ui.outline?.initial));
	styles.push(...positionCSS(props.ui.position));
	styles.push(...transformationCSS(props.ui.transformation));
	styles.push(...backgroundCSS(props.ui.background));
	styles.push(`background-color: ${colorValue(props.ui.backgroundColor)}`);
	styles.push(...paddingCSS(props.ui.padding));
	styles.push(...fontCSS(props.ui.font));

	if (props.ui.textColor) styles.push(`color: ${colorValue(props.ui.textColor)}`);
	if (props.ui.opacity) styles.push(`opacity: ${100 - props.ui.opacity}%`);
	if (props.ui.gap) styles.push(`column-gap:${cssLengthValue(props.ui.gap)}`);
	if ((props.ui.orientation !== OrientationValues.Horizontal || props.ui.wrap) && props.ui.gap)
		styles.push(`row-gap:${cssLengthValue(props.ui.gap)}`);

	return CssClasses.getOrCreate(styles);
});

const focusClass = computed<string | undefined>(() => {
	const styles: string[] = [];
	if (props.ui.border?.focused) styles.push(...borderCSS(props.ui.border.focused));
	if (props.ui.outline?.focused) styles.push(...outlineCSS(props.ui.outline.focused));
	if (props.ui.backgroundColorStates?.focus)
		styles.push(`background-color: ${colorValue(props.ui.backgroundColorStates.focus)}`);

	if (!styles.length) return;
	return CssClasses.getOrCreate(styles, 'focus');
});

const focusWithinClass = computed<string | undefined>(() => {
	const styles: string[] = [];
	if (props.ui.border?.focusWithin) styles.push(...borderCSS(props.ui.border.focusWithin));
	if (props.ui.outline?.focusWithin) styles.push(...outlineCSS(props.ui.outline.focusWithin));
	if (!styles.length) return;
	return CssClasses.getOrCreate(styles, 'focus-within');
});

const hoverClass = computed<string | undefined>(() => {
	const styles: string[] = [];
	if (props.ui.border?.hovered) styles.push(...borderCSS(props.ui.border.hovered));
	if (props.ui.outline?.hovered) styles.push(...outlineCSS(props.ui.outline.hovered));
	if (props.ui.backgroundColorStates?.hover)
		styles.push(`background-color: ${colorValue(props.ui.backgroundColorStates.hover)}`);

	if (!styles.length) return;
	return CssClasses.getOrCreate(styles, 'hover');
});

const isIconButton = computed<boolean>(() => {
	const firstChild = props.ui.children?.value[0];
	return (
		props.ui.children?.value.length == 1 &&
		(firstChild instanceof Img || (firstChild instanceof Accessible && firstChild.content instanceof Img))
	);
});

function getAlignmentClasses(): string[] {
	if (props.ui.orientation === OrientationValues.Horizontal) {
		switch (props.ui.alignment) {
			case AlignmentValues.Stretch:
				return ['items-stretch'];
			case AlignmentValues.Leading:
				return ['justify-start', 'items-center'];
			case AlignmentValues.Trailing:
				return ['justify-end', 'items-center'];
			case AlignmentValues.Center:
				return ['justify-center', 'items-center'];
			case AlignmentValues.TopLeading:
				return ['justify-start', 'items-start'];
			case AlignmentValues.BottomLeading:
				return ['justify-start', 'items-end'];
			case AlignmentValues.TopTrailing:
				return ['justify-end', 'items-start'];
			case AlignmentValues.Top:
				return ['justify-center', 'items-start'];
			case AlignmentValues.BottomTrailing:
				return ['justify-end', 'items-end'];
			case AlignmentValues.Bottom:
				return ['justify-center', 'items-end'];
			default:
				return ['justify-center', 'items-center'];
		}
	} else {
		switch (props.ui.alignment) {
			case AlignmentValues.Stretch:
				return ['items-stretch'];
			case AlignmentValues.Leading:
				return ['justify-center', 'items-start'];
			case AlignmentValues.Trailing:
				return ['justify-center', 'items-end'];
			case AlignmentValues.Center:
				return ['justify-center', 'items-center'];
			case AlignmentValues.TopLeading:
				return ['justify-start', 'items-start'];
			case AlignmentValues.BottomLeading:
				return ['justify-end', 'items-start'];
			case AlignmentValues.TopTrailing:
				return ['justify-start', 'items-end'];
			case AlignmentValues.Top:
				return ['justify-start', 'items-center'];
			case AlignmentValues.BottomTrailing:
				return ['justify-end', 'items-end'];
			case AlignmentValues.Bottom:
				return ['justify-end', 'items-center'];
			default:
				return ['justify-center', 'items-center'];
		}
	}
}

function getAnimationClass(): string | undefined {
	switch (props.ui.animation) {
		case AnimationValues.AnimateBounce:
			return 'animate-bounce';
		case AnimationValues.AnimatePing:
			return 'animate-ping';
		case AnimationValues.AnimatePulse:
			return 'animate-pulse';
		case AnimationValues.AnimateSpin:
			return 'animate-spin';
		case AnimationValues.AnimateTransition:
			return 'transition-all';
	}
}

function getPresetClasses(): string[] {
	const presetClasses: string[] = [];

	switch (props.ui.stylePreset) {
		case StylePresetValues.StyleButtonPrimary:
			presetClasses.push('button-primary');
			break;
		case StylePresetValues.StyleButtonSecondary:
			presetClasses.push('button-secondary');
			break;
		case StylePresetValues.StyleButtonTertiary:
			presetClasses.push('button-tertiary');
			break;
		case StylePresetValues.StyleButtonPrimaryCritical:
			presetClasses.push('button-primary', 'critical');
			break;
		case StylePresetValues.StyleButtonSecondaryCritical:
			presetClasses.push('button-secondary', 'critical');
			break;
		case StylePresetValues.StyleButtonTertiaryCritical:
			presetClasses.push('button-tertiary', 'critical');
			break;
	}

	if (props.ui.disabled) presetClasses.push('disabled');

	if (props.ui.stylePreset) {
		if (isIconButton.value) {
			presetClasses.push('!p-0', '!w-10');
		}
	}

	return presetClasses;
}

function onClick(event: MouseEvent) {
	if (props.ui.action) {
		// the browser forwards the click to the control of the label, and the stack handles that one instead
		if (isForwardedLabelClick(event.target as Element | null, event.currentTarget as Element)) return;

		event.stopPropagation();
		serviceAdapter.sendEvent(new FunctionCallRequested(props.ui.action, nextRID()));
	}
}

function onKeydown(event: KeyboardEvent) {
	if (props.ui.action) {
		event.stopPropagation();
		if (handlesKeysItself(event.target as Element | null, event.currentTarget as Element)) return;

		if (event.code === 'Enter' || event.code === 'Space') {
			serviceAdapter.sendEvent(new FunctionCallRequested(props.ui.action, nextRID()));
		}
	}
}
</script>

<template>
	<component
		:is="ui.htmlTag || 'div'"
		v-if="isDiv || ui.htmlTag"
		:id="id"
		:class="classes"
		:title="props.ui.accessibilityLabel"
		:aria-label="props.ui.accessibilityLabel"
		:tabindex="focusable ? 0 : undefined"
		v-on="ui.action ? { click: onClick, keydown: onKeydown } : {}"
	>
		<ui-generic v-for="childUi in props.ui.children?.value" :ui="childUi" />
	</component>

	<button
		v-else-if="isButton"
		:id="id"
		:tabindex="focusable ? 0 : -1"
		:disabled="props.ui.disabled"
		:class="classes"
		:title="props.ui.accessibilityLabel || (isIconButton ? $t('button.iconButtonFallback') : undefined)"
		:aria-label="props.ui.accessibilityLabel || (isIconButton ? $t('button.iconButtonFallback') : undefined)"
		@click="onClick"
	>
		<ui-generic v-for="childUi in props.ui.children?.value" :ui="childUi" />
	</button>

	<a
		v-else-if="isA"
		:id="id"
		:class="classes"
		:href="props.ui.url"
		:target="props.ui.target"
		:title="props.ui.accessibilityLabel || (isIconButton ? $t('link.iconLinkFallback') : undefined)"
		:aria-label="props.ui.accessibilityLabel || (isIconButton ? $t('link.iconLinkFallback') : undefined)"
		:tabindex="ui.disabled ? -1 : 0"
		@click="(event: MouseEvent) => routeLinkClick(serviceAdapter, event)"
	>
		<ui-generic v-for="childUi in props.ui.children?.value" :ui="childUi" />
	</a>
</template>
