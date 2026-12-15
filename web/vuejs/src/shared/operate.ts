/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/**
 * This file lets an agent operate the page like a person, see CallOperate. It is loaded on demand, thus an application
 * without such an agent never pays for it. The agent names the elements by the numbers of its last snapshots, and
 * operateRefs.ts decides, whether a number still means the same element.
 */
import { nextTick } from 'vue';
import { isCaptureExcluded } from '@/components/shared/dock';
import { isHttpEndpoint, navigating, requestNavigatedRendering } from '@/eventhandling';
import ConnectionHandler from '@/shared/network/connectionHandler';
import type { Channel } from '@/shared/network/serviceAdapter';
import {
	type Entry,
	explain,
	explicitID,
	match,
	MAX_CONTEXT,
	type Target,
	trust,
	withoutDigits,
} from '@/shared/operateRefs';
import { type CallOperate, type NagoEvent, OperateActionValues, RootViewInvalidated } from '@/shared/proto/nprotoc_gen';
import { ariaSnapshot, blockedBy, capture, type CaptureOptions, type CaptureResult } from '@/shared/screenshot';

/** Numbered is an entry together with its DOM element, which must not be kept alive. */
interface Numbered extends Entry {
	el: WeakRef<Element>;
}

/** Found is a target, which is on the page now. */
interface Found extends Target {
	el: Element;
}

interface Snapshot {
	url: string;
	entries: Map<number, Numbered>;
	/** fresh tells, that the page has not been rendered since the snapshot. */
	fresh: boolean;
	/** checkedAt is when the entries have been checked for the last time, see trust, or 0. */
	checkedAt: number;
}

// An agent may still use the numbers of a former snapshot, e.g. after it has looked at a part of the page only.
const MAX_SNAPSHOTS = 3;

// Steps within this time belong to the same list of steps of the agent, see trust.
const SAME_RUN_MS = 10_000;

const snapshots: Snapshot[] = [];

// Numbers are never used twice, so a number of a forgotten snapshot cannot hit another element.
let lastRef = 0;

// Snapshots and operations run one after the other, so that a late snapshot of the former page cannot come in between.
let queue: Promise<unknown> = Promise.resolve();

function enqueue<T>(fn: () => Promise<T>): Promise<T> {
	const res = queue.then(fn, fn);
	queue = res.catch(() => undefined);
	return res;
}

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** captureWithRefs is like capture, but the snapshot also numbers the elements, which can be operated. */
export function captureWithRefs(chan: Channel, opts: CaptureOptions): Promise<CaptureResult> {
	return enqueue(async () => {
		await arrived(chan);
		return capture({ ...opts, snapshotOf: numberedSnapshot });
	});
}

function numberedSnapshot(root: Element): string {
	const snap: Snapshot = { url: currentURL(), entries: new Map(), fresh: true, checkedAt: 0 };
	const contextOf = contexts();

	const text = ariaSnapshot(root, (el, role, name) => {
		if (blockedBy(el)) return undefined;

		lastRef++;
		const target: Target = { role, name, id: explicitID(el.id), context: contextOf(el, name) };
		snap.entries.set(lastRef, {
			...target,
			el: new WeakRef(el),
			unique: false,
			trusted: false,
			warned: performance.now() < (warnedUntil.get(warningOf(target)) ?? 0),
		});
		return lastRef;
	});

	// an element, which is unique within the captured part, may have siblings outside of it
	const amount = new Map<string, number>();
	const all = root === document.body ? Array.from(snap.entries.values()) : targets();
	for (const t of all) {
		amount.set(kindOf(t), (amount.get(kindOf(t)) ?? 0) + 1);
	}
	for (const entry of snap.entries.values()) {
		entry.unique = amount.get(kindOf(entry)) === 1;
	}

	if (snap.entries.size > 0) {
		snapshots.push(snap);
		if (snapshots.length > MAX_SNAPSHOTS) snapshots.shift();
		watchRendering(snap);
	}

	return text;
}

function kindOf(t: Target): string {
	return `${t.role} ${t.name}`;
}

function currentURL(): string {
	return window.location.pathname + window.location.search;
}

/** watchRendering clears the fresh flag with the next rendering. It listens no longer than that. */
function watchRendering(snap: Snapshot): void {
	const onEvent = (evt: NagoEvent) => {
		if (!(evt instanceof RootViewInvalidated)) return;

		snap.fresh = false;
		// not right now, because the handler iterates over its listeners
		queueMicrotask(() => ConnectionHandler.removeEventListener(onEvent));
	};
	ConnectionHandler.addEventListener(onEvent);
}

/** targets returns all elements of the page, which a person could operate, if nothing blocks them. */
function targets(): Found[] {
	const res: Found[] = [];
	const contextOf = contexts();
	ariaSnapshot(document.body, (el, role, name) => {
		res.push({ el, role, name, id: explicitID(el.id), context: contextOf(el, name) });
		return undefined;
	});
	return res;
}

/**
 * contexts returns a function for the text around an element: the one of the closest ancestor, which says more than the
 * element itself, e.g. of its row. It remembers the texts, because the elements share most of their ancestors.
 */
function contexts(): (el: Element, name: string) => string {
	const texts = new Map<Element, string>();
	const textOf = (el: Element) => {
		let t = texts.get(el);
		if (t === undefined) {
			t = (el.textContent ?? '').replace(/\s+/g, ' ').trim();
			// one character more than allowed tells, that it is not local
			if (t.length > MAX_CONTEXT) t = t.substring(0, MAX_CONTEXT + 1);
			texts.set(el, t);
		}
		return t;
	};

	return (el, name) => {
		const own = textOf(el);
		for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
			const t = textOf(p);
			if (t !== '' && t !== own && t !== name) return t;
		}
		return '';
	};
}

// The agent has been told, that the context of these targets changes, see warningOf. It is forgotten after a while,
// because later the numbers within the text may mean something else.
const warnedUntil = new Map<string, number>();
const WARNED_MS = 60_000;

/** warningOf identifies a target by what stays the same, e.g. "4 seconds ago". Its element may be reused by vue. */
function warningOf(t: Target): string {
	return JSON.stringify([currentURL(), t.role, t.name, withoutDigits(t.context)]);
}

/** arrived waits until a requested page is there and the page does not change any more, but not forever. */
async function arrived(chan: Channel): Promise<void> {
	const start = performance.now();
	let requested = false;
	while (navigating() && performance.now() - start < 5000) {
		if (!requested && performance.now() - start > 250) {
			requested = true;
			requestNavigatedRendering(chan);
		}

		await sleep(20);
	}

	await nextTick();

	// the first use of a component loads its code, so it appears a bit later
	await new Promise<void>((resolve) => {
		const done = () => {
			observer.disconnect();
			clearTimeout(quiet);
			clearTimeout(limit);
			resolve();
		};
		const observer = new MutationObserver(() => {
			clearTimeout(quiet);
			quiet = setTimeout(done, 60);
		});
		let quiet = setTimeout(done, 60);
		const limit = setTimeout(done, 600);
		observer.observe(document.body, { childList: true, subtree: true });
	});
}

/**
 * operate executes the call. It throws an error with the reason for the agent, if it has done nothing or if a field has
 * not accepted its text.
 */
export function operate(chan: Channel, call: CallOperate): Promise<void> {
	return enqueue(async () => {
		await arrived(chan);

		const el = call.ref ? find(call.ref) : undefined;
		if (el) {
			el.scrollIntoView({ block: 'nearest', inline: 'nearest' });
			highlight(el);
		}

		switch (call.action) {
			case OperateActionValues.OperateClick:
				click(required(el));
				break;
			case OperateActionValues.OperateSetText:
				await setText(required(el), call.text ?? '');
				break;
			case OperateActionValues.OperateSelect:
				await select(required(el), call.text ?? '');
				break;
			case OperateActionValues.OperatePress:
				press(el, call.text ?? '');
				break;
			default:
				throw new Error(`unknown action ${call.action}`);
		}

		// the answer must follow the events, which the page sends now. A form waits for its fields (see UiForm.vue).
		await (el?.closest('form') ? sleep(100) : nextTick());
		await nextTick();
	});
}

function required(el: Element | undefined): HTMLElement {
	if (!el) throw new Error('the ref of the element is missing');
	return el as HTMLElement;
}

/** find returns the element with the given number, if it still means the same and can be operated. */
function find(ref: number): Element {
	const snap = snapshots.find((s) => s.entries.has(ref));
	const entry = snap?.entries.get(ref);
	if (!snap || !entry) throw new Error(`[ref=${ref}] is unknown or too old, use the numbers of the latest snapshot`);

	if (snap.url !== currentURL()) {
		throw new Error(`[ref=${ref}] belongs to another page, use the numbers of the latest snapshot`);
	}

	const all = targets();
	const sameOf = (e: Entry) => {
		const el = (e as Numbered).el.deref();
		return el ? all.findIndex((t) => t.el === el) : -1;
	};

	const now = performance.now();
	if (snap.checkedAt === 0 || now - snap.checkedAt > SAME_RUN_MS) {
		trust(Array.from(snap.entries.values()), all, sameOf, snap.fresh);
	}
	snap.checkedAt = now;

	const m = match(entry, all, sameOf(entry), snap.fresh);
	if (m.kind !== 'found') {
		if (m.kind === 'changed') {
			warnedUntil.forEach((until, key) => {
				if (until < now) warnedUntil.delete(key);
			});
			warnedUntil.set(warningOf(entry), now + WARNED_MS);
		}
		throw new Error(explain(ref, entry, m));
	}

	const el = all[m.index].el;
	const what = `${entry.role} ${JSON.stringify(entry.name)} [ref=${ref}]`;
	switch (blockedBy(el)) {
		case 'disabled':
			throw new Error(`${what} is disabled`);
		case 'blocked':
			throw new Error(`${what} is blocked by an open dialog, a user cannot reach it either`);
	}

	if (isCaptureExcluded(el)) throw new Error(`${what} is not on the screen any more`);

	return el;
}

/** highlight shows the user for a moment, what the agent operates. */
function highlight(el: Element): void {
	el.animate?.(
		[
			{ outline: '3px solid var(--I0)', outlineOffset: '2px' },
			{ outline: '3px solid transparent', outlineOffset: '2px' },
		],
		{ duration: 900 }
	);
}

function click(el: HTMLElement): void {
	const anchor = el.closest('a');
	if (anchor?.hasAttribute('href')) checkLink(anchor);

	if (el instanceof HTMLInputElement && el.type === 'file') {
		throw new Error('only the user can choose a file');
	}

	// some components only listen to the single events of a click, e.g. an open select closes by a pointerdown
	const rect = el.getBoundingClientRect();
	const init = {
		bubbles: true,
		cancelable: true,
		composed: true,
		clientX: rect.x + rect.width / 2,
		clientY: rect.y + rect.height / 2,
	};
	el.dispatchEvent(new PointerEvent('pointerdown', { ...init, isPrimary: true, pointerType: 'mouse' }));
	el.dispatchEvent(new MouseEvent('mousedown', init));
	el.dispatchEvent(new PointerEvent('pointerup', { ...init, isPrimary: true, pointerType: 'mouse' }));
	el.dispatchEvent(new MouseEvent('mouseup', init));
	el.click();
}

/** checkLink refuses links, which the agent cannot follow, because they leave the application or this tab. */
function checkLink(a: HTMLAnchorElement): void {
	const url = new URL(a.href, window.location.href);
	if (a.target !== '' && a.target !== '_self') {
		throw new Error(`the link opens another tab, which cannot be inspected: ${url.href}`);
	}

	if (url.origin !== window.location.origin) {
		throw new Error(`the link leaves the application: ${url.href}`);
	}

	if (a.hasAttribute('download') || isHttpEndpoint(url.pathname)) {
		throw new Error(`the link is a download and no page: ${url.href}`);
	}
}

const textTypes = new Set(['text', 'search', 'email', 'tel', 'url', 'number']);

function textField(el: HTMLElement): HTMLInputElement | HTMLTextAreaElement {
	if (el instanceof HTMLInputElement && el.type === 'password') {
		throw new Error('only the user can enter a password');
	}

	if (!(el instanceof HTMLTextAreaElement) && !(el instanceof HTMLInputElement && textTypes.has(el.type))) {
		throw new Error('the element is no text field, or it is an editor, which is not supported');
	}

	if (el.readOnly) throw new Error('the field is read only');

	return el;
}

async function setText(el: HTMLElement, text: string): Promise<void> {
	const field = textField(el);
	if (field.maxLength >= 0 && text.length > field.maxLength) {
		throw new Error(`the field accepts at most ${field.maxLength} characters`);
	}

	setValue(field, text);
	field.dispatchEvent(new Event('input', { bubbles: true }));
	await nextTick();

	// e.g. a field for numbers removes anything else, but others may also format the text
	const accepted = text === '' || field.value !== '';

	// submits the value immediately. The focus itself stays, where the user has left it.
	field.dispatchEvent(new FocusEvent('focusout', { bubbles: true }));
	if (!accepted) throw new Error(`the field does not accept ${JSON.stringify(text)} and is empty now`);
}

/** setValue sets the value by the prototype, so that vue notices the change like one of the user. */
function setValue(field: HTMLInputElement | HTMLTextAreaElement, value: string): void {
	const proto = field instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
	Object.getOwnPropertyDescriptor(proto, 'value')!.set!.call(field, value);
}

interface Option {
	label: string;
	disabled: boolean;
	choose: () => void | Promise<void>;
}

async function select(el: HTMLElement, label: string): Promise<void> {
	await pick(optionsOf(el), label).choose();
}

function optionsOf(el: HTMLElement): Option[] {
	if (el instanceof HTMLSelectElement) {
		return Array.from(el.options).map((o, i) => ({
			label: o.text.trim(),
			disabled: o.disabled,
			choose: () => {
				el.selectedIndex = i;
				el.dispatchEvent(new Event('input', { bubbles: true }));
				el.dispatchEvent(new Event('change', { bubbles: true }));
			},
		}));
	}

	// see SelectORA.vue, whose options also exist while it is closed
	const list =
		el.getAttribute('role') === 'combobox' && document.getElementById(el.getAttribute('aria-controls') ?? '');
	if (!list) throw new Error('the element is no select, click it instead');

	return Array.from(list.querySelectorAll<HTMLButtonElement>('[role=option]')).map((o) => ({
		label: (o.firstElementChild ?? o).textContent?.trim() ?? '',
		disabled: o.disabled,
		choose: async () => {
			if (el.getAttribute('aria-expanded') !== 'true') {
				el.click();
				await nextTick();
			}
			o.click();
		},
	}));
}

const MAX_LISTED_OPTIONS = 50;

function pick(options: Option[], label: string): Option {
	const wanted = label.trim();
	const same = options.filter((o) => o.label === wanted);
	const found = same.length > 0 ? same : options.filter((o) => o.label.toLowerCase() === wanted.toLowerCase());

	if (found.length === 0) {
		const listed = options.slice(0, MAX_LISTED_OPTIONS).map((o) => JSON.stringify(o.label));
		if (options.length > listed.length) listed.push(`and ${options.length - listed.length} more`);
		throw new Error(`there is no option ${JSON.stringify(wanted)}, but ${listed.join(', ') || 'none at all'}`);
	}

	if (found[0].disabled) throw new Error(`the option ${JSON.stringify(wanted)} is disabled`);

	return found[0];
}

function press(el: Element | undefined, key: string): void {
	if (key === 'Escape') {
		pressKey(el ?? document.activeElement ?? document.body, key);
		return;
	}

	if (key !== 'Enter') throw new Error(`the key must be Enter or Escape, but it is ${JSON.stringify(key)}`);

	const field = textField(required(el));
	const untouched = pressKey(field, 'Enter');

	// a browser submits the form only for a real key press
	if (untouched && field instanceof HTMLInputElement) field.form?.requestSubmit();
}

/** pressKey returns false, if the page has handled the key itself. */
function pressKey(el: Element, key: string): boolean {
	const init = { key, code: key, bubbles: true, cancelable: true, composed: true };
	const untouched = el.dispatchEvent(new KeyboardEvent('keydown', init));
	el.dispatchEvent(new KeyboardEvent('keyup', init));
	return untouched;
}
