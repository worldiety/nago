<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<template>
	<a href="#main" class="skip-link" @click.prevent="skipToMainContent">
		{{ $t('skipLink.label') }}
	</a>
</template>

<script setup lang="ts">
const SKIP_TARGET_ATTR = 'data-skip-link-target';
const H1_SELECTOR = 'h1, [role="heading"][aria-level="1"]';
const HEADING_SELECTOR = 'h1, h2, h3, h4, h5, h6, [role="heading"]';
const FOCUSABLE_SELECTOR = [
	'a[href]',
	'button:not([disabled])',
	'input:not([disabled]):not([type="hidden"])',
	'select:not([disabled])',
	'textarea:not([disabled])',
	'[contenteditable=""], [contenteditable="true"]',
	'[tabindex]:not([tabindex="-1"])',
].join(', ');

function isRendered(el: Element): boolean {
	return el instanceof HTMLElement && el.getClientRects().length > 0;
}

function firstRendered(selector: string, root: Document | Element = document): HTMLElement | null {
	return (Array.from(root.querySelectorAll(selector)).find(isRendered) as HTMLElement | undefined) ?? null;
}

// Screen readers only announce the landmark role when a container like <main> gets focus, so prefer
// its first heading, then its first focusable element, and only fall back to the container itself.
function meaningfulTargetIn(container: HTMLElement): HTMLElement {
	return (
		firstRendered(H1_SELECTOR, container) ??
		firstRendered(HEADING_SELECTOR, container) ??
		firstRendered(FOCUSABLE_SELECTOR, container) ??
		container
	);
}

// Returns the first rendered element that follows the first rendered <nav> in document order,
// skipping anything contained in the nav itself.
function firstElementAfterNav(): HTMLElement | null {
	const nav = firstRendered('nav, [role="navigation"]');
	if (!nav) return null;

	for (let node: Element | null = nav; node && node !== document.body; node = node.parentElement) {
		for (let sibling = node.nextElementSibling; sibling; sibling = sibling.nextElementSibling) {
			if (isRendered(sibling)) return sibling as HTMLElement;
		}
	}

	return null;
}

function findSkipTarget(): HTMLElement | null {
	const main = firstRendered('main, [role="main"]');
	if (main) return meaningfulTargetIn(main);

	const h1 = firstRendered(H1_SELECTOR);
	if (h1) return h1;

	const afterNav = firstElementAfterNav();
	return afterNav ? meaningfulTargetIn(afterNav) : null;
}

function skipToMainContent(): void {
	const target = findSkipTarget();
	if (!target) return;

	if (target.tabIndex < 0 && !target.hasAttribute('tabindex')) {
		target.setAttribute('tabindex', '-1');
		target.setAttribute(SKIP_TARGET_ATTR, '');
		target.addEventListener(
			'blur',
			() => {
				target.removeAttribute('tabindex');
				target.removeAttribute(SKIP_TARGET_ATTR);
			},
			{ once: true }
		);
	}

	target.focus({ preventScroll: true });
	target.scrollIntoView({ block: 'start' });
}
</script>

<style scoped>
@reference '@/assets/css/tailwind.css';

.skip-link {
	@apply fixed top-2 left-2 z-[100] rounded-md bg-M1 px-4 py-2 text-M8 font-semibold shadow-lg;
	@apply outline-2 outline-offset-2 outline-I0;
}

.skip-link:not(:focus-visible) {
	@apply sr-only;
}
</style>

<style>
[data-skip-link-target]:focus {
	outline: none;
}
</style>
