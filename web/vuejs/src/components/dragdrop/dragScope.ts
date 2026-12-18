/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import type { InjectionKey } from 'vue';
import type { Entry, List } from '@/components/dragdrop/dragOrder';
import type { Space } from '@/components/dragdrop/dragPlaces';
import type { DragItem } from '@/shared/proto/nprotoc_gen';

/** ListEntry is an entry of a list with its view. */
export interface ListEntry extends Entry {
	/** key is unique within the list, also for an entry without an id. */
	readonly key: string;
	readonly ui: DragItem;
}

/** ScopeList is a list on the page. */
export interface ScopeList extends List<ListEntry> {
	readonly label: string;
	/** layout tells, how the list arranges its entries: one below the other, in one row, in several ones or in a grid. */
	readonly layout: 'column' | 'row' | 'wrap' | 'grid';
	/** el contains the entries. It is null, until the list has been mounted. */
	readonly el: HTMLElement | null;
}

/** DragScopeContext connects the lists, entries and grips with the scope around them. All its values are reactive. */
export interface DragScopeContext {
	/** active tells, that entries can be moved at all. */
	readonly active: boolean;
	/** register makes a list known and returns the function, which removes it. */
	register(list: ScopeList): () => void;
	/** registerItem makes the element of an entry known and returns the function, which removes it. */
	registerItem(item: string, el: HTMLElement): () => void;
	/** registerGrip makes the grip of an entry known and returns the function, which removes it. */
	registerGrip(item: string, el: HTMLElement): () => void;

	/** entriesOf returns the entries of a list in the order, which the user sees. */
	entriesOf(list: ScopeList): readonly ListEntry[];
	/** space is the space, which the entries make for the dragged one, or null without a drag. */
	readonly space: Space | null;
	/** into is the id of the entry, into which the dragged one or the one moved by the keyboard would go, or empty. */
	readonly into: string;
	/** forbidden is the id of the list below the pointer, if that does not accept the dragged entry. */
	readonly forbidden: string;
	/** messageAt returns the message, which the list shows. */
	messageAt(list: ScopeList): string;

	isDragged(item: string): boolean;
	/** isLanding tells, that the preview still flies to the place of the entry. */
	isLanding(item: string): boolean;
	/** isPending tells, that the server has not acknowledged the move of the entry yet. */
	isPending(item: string): boolean;
	/** isMovedByKey tells, that the entry stands at a place, which the user has not confirmed yet. */
	isMovedByKey(item: string): boolean;
	hasMenu(item: string): boolean;

	press(e: PointerEvent, entry: ListEntry, el: HTMLElement): void;
	gripKeydown(e: KeyboardEvent, entry: ListEntry): void;
	gripClick(entry: ListEntry, grip: HTMLElement): void;
	gripBlur(entry: ListEntry): void;
	/** hintId is the id of the element, which explains the keys of a grip. */
	readonly hintId: string;
}

export const dragScopeKey: InjectionKey<DragScopeContext> = Symbol('dragScope');

/** DragItemContext is the entry around a grip. */
export interface DragItemContext {
	readonly entry: ListEntry;
	/** contentId is the id of the element with the content, whose text names an entry without a label. */
	readonly contentId: string;
}

export const dragItemKey: InjectionKey<DragItemContext> = Symbol('dragItem');
