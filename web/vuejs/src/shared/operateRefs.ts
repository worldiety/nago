/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/**
 * An agent names an element by the number, which it got within a snapshot. Until it operates the element, the page has
 * usually been rendered again, and vue reuses the DOM elements: after the first row of a list has been removed, its
 * button belongs to the former second row. Thus, the element itself proves nothing, and this file decides by what a
 * person sees, whether a number still means the same.
 *
 * It does not touch the DOM, so that node can test it.
 */

/** Target describes an element, which a person could operate. */
export interface Target {
	/** role is the accessible role, e.g. button. */
	role: string;
	/** name is the accessible name, e.g. the title of the button. */
	name: string;
	/** id is the id, which the application has set, or empty. */
	id: string;
	/** context is the text around the element, e.g. of its row, see isLocal. */
	context: string;
}

/** Entry is a target, as it was within the snapshot. */
export interface Entry extends Target {
	/** unique tells, that no other element of the page had the same role and name. */
	unique: boolean;
	/** trusted tells, that the context does not matter any more, see trust. */
	trusted: boolean;
	/** warned tells, that the agent already knows, that the context changes, see match. */
	warned: boolean;
}

/** MAX_CONTEXT is the length, up to which a context belongs to the element rather than to the whole page. */
export const MAX_CONTEXT = 300;

export type Match =
	| { kind: 'found'; index: number }
	| { kind: 'gone' }
	| { kind: 'ambiguous'; count: number }
	| { kind: 'changed'; before: string; after: string };

/** isLocal tells, whether the context is the one of a row or a card and not just the text of the whole page. */
function isLocal(context: string): boolean {
	return context !== '' && context.length <= MAX_CONTEXT;
}

function sameContext(entry: Entry, candidate: Target): boolean {
	if (entry.context === candidate.context) return true;

	// a text like "3 seconds ago" must not block the element forever
	return entry.warned && withoutDigits(entry.context) === withoutDigits(candidate.context);
}

/** withoutDigits returns what stays the same within a text, which counts. */
export function withoutDigits(s: string): string {
	return s.replace(/\d+/g, '#');
}

/**
 * match finds the element, which the entry means, among all targets, which are on the page now.
 *
 * @param entry the element within the snapshot
 * @param targets all elements, which are on the page now
 * @param same the index of the target with the same DOM element as the entry or -1
 * @param fresh tells, that the page has not been rendered since the snapshot
 */
export function match(entry: Entry, targets: readonly Target[], same: number, fresh: boolean): Match {
	const before = same >= 0 ? targets[same] : undefined;
	if (fresh && before && before.role === entry.role && before.name === entry.name) {
		return { kind: 'found', index: same };
	}

	let candidates = targets.map((_, i) => i).filter((i) => targets[i].role === entry.role);

	if (entry.id !== '') {
		const withID = candidates.filter((i) => targets[i].id === entry.id);
		if (withID.length === 0) return { kind: 'gone' };

		if (withID.length === 1) {
			const found = targets[withID[0]];
			if (found.name === entry.name || entry.trusted) return { kind: 'found', index: withID[0] };

			return { kind: 'changed', before: entry.name, after: found.name };
		}

		// nago does not enforce unique ids
		candidates = withID;
	}

	candidates = candidates.filter((i) => targets[i].name === entry.name);
	if (candidates.length === 0) return { kind: 'gone' };

	if (entry.unique && candidates.length === 1) {
		const found = targets[candidates[0]];
		if (entry.trusted || !isLocal(entry.context) || sameContext(entry, found)) {
			return { kind: 'found', index: candidates[0] };
		}

		return { kind: 'changed', before: entry.context, after: found.context };
	}

	const withContext = candidates.filter((i) => targets[i].context === entry.context);
	if (withContext.length === 1) return { kind: 'found', index: withContext[0] };
	if (withContext.length === 0) return { kind: 'gone' };

	return { kind: 'ambiguous', count: withContext.length };
}

/**
 * trust marks the entries, whose element is still the same right before the first operation after a snapshot. From
 * there on the agent itself changes the page, e.g. a counter beside a button, thus the context of an element, which is
 * the only one of its kind, says nothing any more. An element of a list is never trusted, because its context is the
 * only difference to the others.
 */
export function trust(
	entries: readonly Entry[],
	targets: readonly Target[],
	sameOf: (entry: Entry) => number,
	fresh: boolean
): void {
	for (const entry of entries) {
		entry.trusted = entry.unique && match(entry, targets, sameOf(entry), fresh).kind === 'found';
	}
}

/** explain tells the agent, why the element has not been operated. */
export function explain(ref: number, entry: Entry, m: Match): string {
	const what = `${entry.role} ${JSON.stringify(entry.name)} [ref=${ref}]`;
	switch (m.kind) {
		case 'gone':
			return `${what} is not on the screen any more`;
		case 'ambiguous':
			return `${what} is ambiguous: the screen has been rendered again and ${m.count} elements look exactly the same, including the text around them. The application can tell them apart by setting an ID`;
		case 'changed':
			return `${what} has changed since the snapshot: ${JSON.stringify(m.before)} became ${JSON.stringify(m.after)}. Check the new snapshot and repeat the step, if it is still what you want`;
		case 'found':
			return '';
	}
}

// ids, which a component generates for itself. They belong to the instance of the component, which vue reuses for
// another element, or just count the elements.
const generatedID = /^(ora_|headlessui-|datepicker-|slider-|switcher_|step_|select_|body-)/;

/** explicitID returns the id, if the application has chosen it, and otherwise an empty string. */
export function explicitID(id: string): string {
	return generatedID.test(id) ? '' : id;
}
