/**
 * Copyright (c) 2025 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { domToCanvas } from 'modern-screenshot';
import { nextTick } from 'vue';
import { DOCK_CONTAINER_ID, isCaptureExcluded, isCaptureExcludedRoot } from '@/components/shared/dock';

/**
 * DEFAULT_MAX_EDGE is the largest edge typical vision models process without downscaling it themselves.
 */
export const DEFAULT_MAX_EDGE = 1568;

export interface CaptureOptions {
	selector?: string;
	image: boolean;
	snapshot: boolean;
	maxEdge?: number;
	/** snapshotOf replaces ariaSnapshot, e.g. to number the elements (see operate.ts). */
	snapshotOf?: (root: Element) => string;
}

export interface CaptureResult {
	pngBase64: string;
	width: number;
	height: number;
	snapshot: string;
}

/**
 * capture renders the current DOM (or the element matched by selector) into a PNG and/or an accessibility
 * snapshot. The PNG is produced by re-rendering the DOM through an SVG foreignObject, thus it is an
 * approximation: cross-origin images without CORS, iframes and videos may be missing.
 *
 * The docks and all elements marked as excluded (see dock.ts) are left out of both, as if they did not exist: the
 * selector never matches them and an image of the whole page ends left of the docks.
 */
export async function capture(opts: CaptureOptions): Promise<CaptureResult> {
	await settle();

	let target: Element | null = document.body;
	if (opts.selector) {
		target = firstCapturable(document.querySelectorAll(opts.selector));
		if (!target) {
			throw new Error(`no element matches selector ${JSON.stringify(opts.selector)}`);
		}
	}

	const res: CaptureResult = { pngBase64: '', width: 0, height: 0, snapshot: '' };

	if (opts.snapshot) {
		res.snapshot = (opts.snapshotOf ?? ariaSnapshot)(target);
	}

	if (opts.image) {
		const el = target as HTMLElement;
		const rect = el.getBoundingClientRect();
		const w = Math.max(1, Math.ceil(Math.max(rect.width, el === document.body ? window.innerWidth : 0)));
		const h = Math.max(1, Math.ceil(Math.max(rect.height, el === document.body ? window.innerHeight : 0)));

		// the docks are left out, thus an image of the whole page ends left of them instead of showing an empty column
		const visibleW = el === document.body ? Math.max(1, w - dockWidthPx()) : w;
		const maxEdge = opts.maxEdge && opts.maxEdge > 0 ? opts.maxEdge : DEFAULT_MAX_EDGE;
		const scale = Math.min(window.devicePixelRatio || 1, maxEdge / Math.max(visibleW, h));

		let canvas = await domToCanvas(el, {
			width: w,
			height: h,
			scale,
			backgroundColor: backgroundOf(el),
			filter: (node) => !(node instanceof Element && isCaptureExcludedRoot(node)),
		});

		if (visibleW < w) {
			canvas = cropWidth(canvas, Math.max(1, Math.round(visibleW * scale)));
		}

		const dataUrl = canvas.toDataURL('image/png');
		res.pngBase64 = dataUrl.substring(dataUrl.indexOf(',') + 1);
		res.width = canvas.width;
		res.height = canvas.height;
	}

	return res;
}

/** firstCapturable returns the first element, which a capture does not leave out. */
function firstCapturable(candidates: NodeListOf<Element>): Element | null {
	for (const el of Array.from(candidates)) {
		if (!isCaptureExcluded(el)) return el;
	}

	return null;
}

/** dockWidthPx returns the width of all docks in css pixels, which is zero without a dock. */
function dockWidthPx(): number {
	const dock = document.getElementById(DOCK_CONTAINER_ID);
	return dock ? dock.getBoundingClientRect().width : 0;
}

/** cropWidth returns a canvas with the left part of the given canvas of the given width in device pixels. */
function cropWidth(src: HTMLCanvasElement, width: number): HTMLCanvasElement {
	if (width >= src.width) return src;

	const dst = document.createElement('canvas');
	dst.width = width;
	dst.height = src.height;
	dst.getContext('2d')?.drawImage(src, 0, 0, width, src.height, 0, 0, width, src.height);
	return dst;
}

/**
 * settle waits until pending vue updates, layout, fonts and images are done, so that a capture requested right
 * after a render shows that render.
 */
async function settle(): Promise<void> {
	await nextTick();
	// a hidden tab renders no frames at all, so it must not wait for them, and it may become hidden meanwhile
	if (document.visibilityState !== 'hidden') {
		await Promise.race([
			new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))),
			new Promise((r) => setTimeout(r, 250)),
		]);
	}
	try {
		await document.fonts?.ready;
	} catch {
		// ignore
	}

	const pending = Array.from(document.images).filter((img) => !img.complete);
	if (pending.length > 0) {
		await Promise.race([
			Promise.all(pending.map((img) => new Promise((r) => img.addEventListener('load', r, { once: true })))),
			new Promise((r) => setTimeout(r, 2000)),
		]);
	}
}

function backgroundOf(el: Element): string | undefined {
	for (let e: Element | null = el; e; e = e.parentElement) {
		const bg = getComputedStyle(e).backgroundColor;
		if (bg && bg !== 'transparent' && bg !== 'rgba(0, 0, 0, 0)') {
			return bg;
		}
	}
	const html = getComputedStyle(document.documentElement).backgroundColor;
	return html && html !== 'rgba(0, 0, 0, 0)' ? html : '#ffffff';
}

// ---------------------------------------------------------------------------------------------------------------
// accessibility snapshot
// ---------------------------------------------------------------------------------------------------------------

/**
 * OperableVisitor is called for each element, which a person could operate, and returns the number of the element or
 * undefined to leave it without a number. An element which is blocked, e.g. by an open dialog, or disabled is visited
 * as well, see blockedBy.
 */
export type OperableVisitor = (el: Element, role: string, name: string) => number | undefined;

/**
 * ariaSnapshot renders an indented YAML-like tree of the accessible structure below root, similar to the aria
 * snapshot of Playwright. Elements without a semantic role are flattened into their parent, so the result
 * contains what a user perceives and not how the DOM is nested. Excluded elements (CAPTURE_EXCLUDED_SELECTOR of
 * dock.ts) are left out together with their descendants.
 *
 * With a visitor, the tree also tells what can be operated: the numbers of the elements like [ref=7], clickable
 * elements without a role, e.g. a card, the controls within the cells of a table, and what an open dialog blocks.
 */
export function ariaSnapshot(root: Element, visit?: OperableVisitor): string {
	const lines: string[] = [];
	walkChildren(root, 0, lines, visit);
	return lines.join('\n');
}

/** blockedBy tells, why a person cannot operate the element right now, or returns an empty string. */
export function blockedBy(el: Element): '' | 'disabled' | 'blocked' {
	if (el.matches(':disabled') || el.getAttribute('aria-disabled') === 'true') return 'disabled';

	// everything behind an open dialog is inert, see modalManager.ts
	return el.closest('[inert]') ? 'blocked' : '';
}

// roles of elements, which a person operates
const operable = new Set([
	'button',
	'link',
	'checkbox',
	'radio',
	'switch',
	'textbox',
	'searchbox',
	'spinbutton',
	'combobox',
	'option',
	'tab',
	'menuitem',
	'menuitemcheckbox',
	'menuitemradio',
	'treeitem',
]);

// clickable is the role of an element, which has an action but no semantic role, e.g. a card. It is only used with a
// visitor.
const CLICKABLE = 'clickable';

// matches the elements, which are walked within a cell instead of taking the text of the cell as its name
const OPERABLE_SELECTOR =
	'a[href],button,input,select,textarea,[role],.cursor-pointer,[style*="cursor: pointer"],[style*="cursor:pointer"]';

/**
 * isClickable tells, whether the element itself has an action. The components mark it by the cursor. A label is left
 * out, because it only forwards the click to its control.
 */
function isClickable(el: Element): boolean {
	if (el.tagName === 'LABEL') return false;

	return el.classList.contains('cursor-pointer') || (el as HTMLElement).style?.cursor === 'pointer';
}

// roles whose accessible name is computed from their content; the content is therefore not repeated as children
const nameFromContent = new Set([
	'button',
	'link',
	'heading',
	'tab',
	'menuitem',
	'menuitemcheckbox',
	'menuitemradio',
	'option',
	'cell',
	'columnheader',
	'rowheader',
	'checkbox',
	'radio',
	'switch',
	'treeitem',
	'tooltip',
]);

// roles which are emitted only when they have visible descendants
const structural = new Set([
	'list',
	'listitem',
	'navigation',
	'main',
	'banner',
	'contentinfo',
	'complementary',
	'region',
	'form',
	'group',
	'table',
	'row',
	'rowgroup',
	'dialog',
	'alertdialog',
	'menu',
	'menubar',
	'tablist',
	'tabpanel',
	'toolbar',
	'tree',
	'grid',
	'alert',
	'status',
	'radiogroup',
]);

function walkChildren(parent: Node, depth: number, out: string[], visit?: OperableVisitor) {
	const root = parent instanceof Element ? (parent.shadowRoot ?? parent) : parent;
	for (const child of Array.from(root.childNodes)) {
		walk(child, depth, out, visit);
	}
}

function walk(node: Node, depth: number, out: string[], visit?: OperableVisitor) {
	if (node.nodeType === Node.TEXT_NODE) {
		const text = collapse(node.textContent ?? '');
		if (text) {
			pushText(out, depth, text);
		}
		return;
	}

	if (!(node instanceof Element) || isHidden(node) || isCaptureExcludedRoot(node)) {
		return;
	}

	const tag = node.tagName.toLowerCase();
	if (tag === 'script' || tag === 'style' || tag === 'template' || tag === 'noscript') {
		return;
	}

	if (tag === 'svg') {
		const name = accessibleName(node, 'img');
		if (name) {
			out.push(`${indent(depth)}- img ${quote(name)}`);
		}
		return;
	}

	let role = roleOf(node);
	const clickable = visit !== undefined && isClickable(node);
	if (!role || role === 'generic' || role === 'presentation' || role === 'none') {
		if (!clickable) {
			walkChildren(node, depth, out, visit);
			return;
		}
		role = CLICKABLE;
	}

	// with a visitor, a cell shows the controls within it
	const walked = visit !== undefined && !operable.has(role) && node.querySelector(OPERABLE_SELECTOR) !== null;

	const name = walked && nameFromContent.has(role) ? '' : accessibleName(node, role);
	let line = `${indent(depth)}- ${role}`;
	if (name) {
		line += ` ${quote(name)}`;
	}
	line += states(node, role);
	if (visit && (clickable || operable.has(role))) {
		line += operability(node, role, name, visit);
	}

	const value = valueOf(node, role);

	if ((nameFromContent.has(role) && !walked) || isLeafRole(role)) {
		out.push(value !== undefined ? `${line}: ${value}` : line);
		return;
	}

	const children: string[] = [];
	walkChildren(node, depth + 1, children, visit);

	if (children.length === 0) {
		if (structural.has(role) && !name && !clickable) {
			return;
		}
		out.push(value !== undefined ? `${line}: ${value}` : line);
		return;
	}

	// a single text child is inlined, as Playwright does
	const onlyText = children.length === 1 && children[0].trimStart().startsWith('- text: ');
	if (onlyText && !name) {
		out.push(`${line}: ${children[0].trimStart().substring('- text: '.length)}`);
		return;
	}

	out.push(`${line}:`);
	out.push(...children);
}

/** operability returns the number of the element, or why it cannot be operated. */
function operability(el: Element, role: string, name: string, visit: OperableVisitor): string {
	// an element, whose role does not tell that it has an action, e.g. a card or a row, is named by its text
	const ref = visit(el, role, operable.has(role) ? name : truncate(collapse(visibleText(el)), 200));
	const block = blockedBy(el);

	let s = role === 'row' || role === 'cell' || role === 'columnheader' ? ' [clickable]' : '';
	if (block === 'blocked') s += ' [blocked]';
	// states already shows [disabled]
	if (ref !== undefined && !block) s += ` [ref=${ref}]`;

	return s;
}

function pushText(out: string[], depth: number, text: string) {
	// merge adjacent text fragments, which are common for inline formatting
	const prefix = `${indent(depth)}- text: `;
	const last = out[out.length - 1];
	if (last !== undefined && last.startsWith(prefix)) {
		out[out.length - 1] = `${last} ${text}`;
		return;
	}
	out.push(prefix + text);
}

function isLeafRole(role: string): boolean {
	return (
		role === 'textbox' ||
		role === 'searchbox' ||
		role === 'spinbutton' ||
		role === 'slider' ||
		role === 'combobox' ||
		role === 'img' ||
		role === 'progressbar' ||
		role === 'separator' ||
		role === 'meter'
	);
}

function isHidden(el: Element): boolean {
	if (el.getAttribute('aria-hidden') === 'true' || (el as HTMLElement).hidden) {
		return true;
	}

	const anyEl = el as any;
	if (typeof anyEl.checkVisibility === 'function') {
		// display:contents elements report false but their children are visible
		const style = getComputedStyle(el);
		if (style.display === 'contents') {
			return false;
		}
		return !anyEl.checkVisibility({ visibilityProperty: true, opacityProperty: false });
	}

	const style = getComputedStyle(el);
	return style.display === 'none' || style.visibility === 'hidden';
}

function roleOf(el: Element): string | undefined {
	const explicit = el.getAttribute('role');
	if (explicit) {
		return explicit.split(/\s+/)[0];
	}

	const tag = el.tagName.toLowerCase();
	switch (tag) {
		case 'a':
			return el.hasAttribute('href') ? 'link' : undefined;
		case 'button':
			return 'button';
		case 'h1':
		case 'h2':
		case 'h3':
		case 'h4':
		case 'h5':
		case 'h6':
			return 'heading';
		case 'input':
			return inputRole(el as HTMLInputElement);
		case 'textarea':
			return 'textbox';
		case 'select':
			return (el as HTMLSelectElement).multiple || (el as HTMLSelectElement).size > 1 ? 'listbox' : 'combobox';
		case 'option':
			return 'option';
		case 'img':
			return (el as HTMLImageElement).alt === '' && el.hasAttribute('alt') ? 'presentation' : 'img';
		case 'ul':
		case 'ol':
			return 'list';
		case 'li':
			return 'listitem';
		case 'table':
			return 'table';
		case 'tr':
			return 'row';
		case 'td':
			return 'cell';
		case 'th':
			return 'columnheader';
		case 'nav':
			return 'navigation';
		case 'main':
			return 'main';
		case 'dialog':
			return 'dialog';
		case 'hr':
			return 'separator';
		case 'progress':
			return 'progressbar';
		case 'meter':
			return 'meter';
		case 'p':
			return 'paragraph';
		case 'form':
			return el.hasAttribute('aria-label') || el.hasAttribute('aria-labelledby') ? 'form' : undefined;
		default:
			return undefined;
	}
}

function inputRole(el: HTMLInputElement): string | undefined {
	switch (el.type) {
		case 'hidden':
			return undefined;
		case 'checkbox':
			return 'checkbox';
		case 'radio':
			return 'radio';
		case 'range':
			return 'slider';
		case 'number':
			return 'spinbutton';
		case 'search':
			return 'searchbox';
		case 'button':
		case 'submit':
		case 'reset':
		case 'image':
			return 'button';
		case 'file':
			return 'button';
		default:
			return 'textbox';
	}
}

function accessibleName(el: Element, role: string): string {
	const labelledBy = el.getAttribute('aria-labelledby');
	if (labelledBy) {
		const text = labelledBy
			.split(/\s+/)
			.map((id) => document.getElementById(id))
			.filter((e): e is HTMLElement => !!e)
			.map((e) => collapse(e.textContent ?? ''))
			.join(' ')
			.trim();
		if (text) return text;
	}

	const ariaLabel = el.getAttribute('aria-label');
	if (ariaLabel && ariaLabel.trim()) {
		return collapse(ariaLabel);
	}

	if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) {
		const labels = el.labels ? Array.from(el.labels) : [];
		const text = labels
			.map((l) => collapse(visibleText(l)))
			.join(' ')
			.trim();
		if (text) return text;
		if (el instanceof HTMLInputElement && ['button', 'submit', 'reset'].includes(el.type) && el.value) {
			return collapse(el.value);
		}
		const placeholder = el.getAttribute('placeholder');
		if (placeholder) return collapse(placeholder);
	}

	if (el instanceof HTMLImageElement) {
		return collapse(el.alt ?? '');
	}

	if (el.tagName.toLowerCase() === 'svg') {
		const title = el.querySelector('title');
		if (title?.textContent) return collapse(title.textContent);
	}

	if (nameFromContent.has(role)) {
		const text = collapse(visibleText(el));
		if (text) return truncate(text, 200);
	}

	const title = el.getAttribute('title');
	if (title) return collapse(title);

	return '';
}

/**
 * visibleText concatenates the text below el, skipping hidden subtrees and form controls.
 */
function visibleText(el: Element): string {
	let s = '';
	for (const child of Array.from(el.childNodes)) {
		if (child.nodeType === Node.TEXT_NODE) {
			s += ' ' + (child.textContent ?? '');
		} else if (child instanceof Element && !isHidden(child)) {
			const tag = child.tagName.toLowerCase();
			if (tag === 'input' || tag === 'textarea' || tag === 'select' || tag === 'script' || tag === 'style') {
				continue;
			}
			if (tag === 'img') {
				s += ' ' + ((child as HTMLImageElement).alt ?? '');
				continue;
			}
			const label = child.getAttribute('aria-label');
			s += ' ' + (label ?? visibleText(child));
		}
	}
	return s;
}

function states(el: Element, role: string): string {
	const s: string[] = [];

	if (role === 'heading') {
		const level = el.getAttribute('aria-level') ?? el.tagName.match(/^H([1-6])$/i)?.[1];
		if (level) s.push(`level=${level}`);
	}

	if (role === 'checkbox' || role === 'radio' || role === 'switch' || role === 'menuitemcheckbox') {
		const aria = el.getAttribute('aria-checked');
		if (aria === 'mixed') s.push('checked=mixed');
		else if (aria === 'true' || (el instanceof HTMLInputElement && el.checked)) s.push('checked');
	}

	if (el.getAttribute('aria-pressed') === 'true') s.push('pressed');
	if (el.getAttribute('aria-selected') === 'true' || (el instanceof HTMLOptionElement && el.selected))
		s.push('selected');

	const expanded = el.getAttribute('aria-expanded');
	if (expanded === 'true') s.push('expanded');
	else if (expanded === 'false') s.push('expanded=false');

	if (el.getAttribute('aria-disabled') === 'true' || (el as HTMLButtonElement).disabled) s.push('disabled');
	if (el.getAttribute('aria-invalid') === 'true') s.push('invalid');
	if (el.getAttribute('aria-required') === 'true' || (el as HTMLInputElement).required) s.push('required');
	if ((el as HTMLInputElement).readOnly) s.push('readonly');
	if (el === document.activeElement && el !== document.body) s.push('focused');

	return s.length > 0 ? ` [${s.join('] [')}]` : '';
}

function valueOf(el: Element, role: string): string | undefined {
	if (el instanceof HTMLInputElement) {
		if (el.type === 'password') {
			return el.value ? '"••••"' : undefined;
		}
		// a combobox with an input is the styled select, see SelectORA.vue
		if (['textbox', 'searchbox', 'spinbutton', 'slider', 'combobox'].includes(role)) {
			return el.value ? quote(truncate(el.value, 500)) : undefined;
		}
		return undefined;
	}

	if (el instanceof HTMLTextAreaElement) {
		return el.value ? quote(truncate(el.value, 500)) : undefined;
	}

	if (el instanceof HTMLSelectElement && role === 'combobox') {
		const opt = el.selectedOptions[0];
		return opt ? quote(collapse(opt.textContent ?? '')) : undefined;
	}

	if (role === 'progressbar' || role === 'slider' || role === 'meter' || role === 'spinbutton') {
		const now = el.getAttribute('aria-valuetext') ?? el.getAttribute('aria-valuenow');
		return now ? quote(now) : undefined;
	}

	return undefined;
}

function collapse(s: string): string {
	return s.replace(/\s+/g, ' ').trim();
}

function truncate(s: string, max: number): string {
	return s.length > max ? s.substring(0, max) + '…' : s;
}

function quote(s: string): string {
	return JSON.stringify(s);
}

function indent(depth: number): string {
	return '  '.repeat(depth);
}
