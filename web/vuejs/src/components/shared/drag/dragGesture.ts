/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { DragPreview } from '@/components/shared/drag/dragPreview';
import { MOUSE_DRAG_PX, TOUCH_HOLD_MS, TOUCH_SLOP_PX } from '@/components/shared/drag/dragRules';
import { DragScroll } from '@/components/shared/drag/dragScroll';

/**
 * Dragging with pointer events instead of the native drag events, which each browser dispatches differently and which a
 * finger does not trigger everywhere. There is at most one gesture at a time, it belongs to the page and not to a
 * component: the server may render anew at any time, also without the dragged element.
 */

/** DragHandlers get the progress of a drag. It ends with exactly one call of drop or cancel. */
export interface DragHandlers {
	/** start is called, once the press has become a drag. */
	start?(): void;
	/**
	 * move is called with each frame and once more right before the drop, also if the pointer rests: the page may have
	 * been scrolled or rendered anew below it.
	 */
	move(x: number, y: number): void;
	drop(): void;
	cancel(): void;
	/**
	 * landing returns the element, to which the preview flies after the drop or the cancel, as it has been rendered then.
	 * Without it, the preview disappears at once.
	 */
	landing?(): HTMLElement | null;
	/** landed is called, when the preview has arrived and is gone. */
	landed?(): void;
}

/** DragOptions differ by what the user presses. */
export interface DragOptions {
	/**
	 * grip tells, that the press is on a grip, which is there only to drag, so that a finger drags at once. It must have the
	 * style touch-action none, otherwise the browser scrolls instead.
	 */
	grip?: boolean;
	/** lifted shows the whole source as if it has been lifted from its place, and not a smaller and paler copy of it. */
	lifted?: boolean;
}

interface Gesture {
	press: PointerEvent;
	pointerId: number;
	/** touch tells, that it is a finger or a pen */
	touch: boolean;
	/** hold tells, that it has to rest first */
	hold: boolean;
	lifted: boolean;
	dragging: boolean;
	startX: number;
	startY: number;
	x: number;
	y: number;
	source: HTMLElement;
	target: EventTarget | null;
	timer: number;
	handlers: DragHandlers;
	preview?: DragPreview;
	scroll?: DragScroll;
	frame: number;
}

let gesture: Gesture | null = null;

/**
 * pressForDrag begins with the press of a pointer on the source. It becomes a drag, once a mouse has moved or a finger has
 * rested. Until then, it may still become a click or a swipe. At a grip, the finger has to move like the mouse.
 */
export function pressForDrag(e: PointerEvent, source: HTMLElement, handlers: DragHandlers, options: DragOptions = {}) {
	if (gesture) {
		// the press belongs already to a source within this one, or it is a further finger
		if (gesture.press === e || gesture.pointerId !== e.pointerId) return;
		// the browser did not tell about the release of the last one
		cancelDrag();
	}
	// the control key with a click opens the context menu on a mac
	if (e.button !== 0 || (e.pointerType === 'mouse' && e.ctrlKey) || isOnScrollbar(e)) return;

	const touch = e.pointerType !== 'mouse';
	const hold = touch && !options.grip;
	gesture = {
		press: e,
		pointerId: e.pointerId,
		touch,
		hold,
		lifted: !!options.lifted,
		dragging: false,
		startX: e.clientX,
		startY: e.clientY,
		x: e.clientX,
		y: e.clientY,
		source,
		target: e.target,
		timer: hold ? window.setTimeout(begin, TOUCH_HOLD_MS) : 0,
		handlers,
		frame: 0,
	};

	window.addEventListener('pointermove', onPointerMove);
	window.addEventListener('pointerup', onPointerUp);
	window.addEventListener('pointercancel', onPointerCancel);
	window.addEventListener('keydown', onKeydown, true);
	document.addEventListener('visibilitychange', onVisibilityChange);
	document.addEventListener('contextmenu', onContextMenu, true);
	// images and links drag natively, which would cancel the pointer
	document.addEventListener('dragstart', preventDefault, true);
	// a touch stays with its first element, also after that has been removed, see also onDragTouchMove
	gesture.target?.addEventListener('touchmove', onDragTouchMove as EventListener, { passive: false });
}

/** isOnScrollbar tells, whether the press moves a scrollbar, which takes its space from the content. */
function isOnScrollbar(e: PointerEvent): boolean {
	const el = e.target;
	if (!(el instanceof HTMLElement)) return false;
	const style = getComputedStyle(el);
	const rect = el.getBoundingClientRect();
	const x = e.clientX - rect.left - el.clientLeft;
	const y = e.clientY - rect.top - el.clientTop;
	// clientLeft contains the border and a scrollbar on the left side, so x is negative on that one
	return (
		(/auto|scroll/.test(style.overflowY) && (x >= el.clientWidth || x < 0)) ||
		(/auto|scroll/.test(style.overflowX) && y >= el.clientHeight)
	);
}

/** cancelDrag ends the gesture without a drop, e.g. because the dragged entry does not exist any more. */
export function cancelDrag() {
	const g = end();
	if (!g?.dragging) return;

	g.handlers.cancel();
	land(g);
}

/** land lets the preview fly to its place. */
function land(g: Gesture) {
	const { landing, landed } = g.handlers;
	if (!landing) {
		g.preview?.remove();
		return;
	}
	g.preview?.flyTo(
		() => landing.call(g.handlers),
		() => landed?.call(g.handlers)
	);
}

/**
 * onDragTouchMove keeps the page from scrolling, while a finger drags. WebKit respects it only, if the listener has been
 * there before the touch, so each element, which can be dragged, registers it.
 */
export function onDragTouchMove(e: TouchEvent) {
	if (gesture?.touch && (gesture.dragging || !gesture.hold) && e.cancelable) e.preventDefault();
}

function begin() {
	const g = gesture;
	if (!g || g.dragging) return;

	window.clearTimeout(g.timer);
	g.dragging = true;
	// the root element is never removed, so the pointer is not lost with the source and not caught by an iframe
	try {
		document.documentElement.setPointerCapture(g.pointerId);
	} catch {
		// the pointer may be gone already
	}
	document.getSelection()?.removeAllRanges();
	document.documentElement.classList.add('drag-active');
	g.preview = new DragPreview(g.source, g.startX, g.startY, g.lifted);
	g.scroll = new DragScroll(() => g);
	if (g.touch) navigator.vibrate?.(10);
	g.frame = requestAnimationFrame(onFrame);
	g.handlers.start?.();
}

function onFrame(now: number) {
	const g = gesture;
	if (!g) return;
	g.frame = requestAnimationFrame(onFrame);
	g.scroll?.step(now);
	g.preview?.moveTo(g.x, g.y);
	g.handlers.move(g.x, g.y);
}

function onPointerMove(e: PointerEvent) {
	const g = gesture;
	if (!g || e.pointerId !== g.pointerId) return;

	g.x = e.clientX;
	g.y = e.clientY;
	if (!g.touch && e.buttons === 0) {
		// the button has been released, where the browser did not see it
		cancelDrag();
		return;
	}
	if (g.dragging) return;

	const distance = Math.hypot(g.x - g.startX, g.y - g.startY);
	if (g.hold) {
		if (distance > TOUCH_SLOP_PX) end();
	} else if (distance >= (g.touch ? TOUCH_SLOP_PX : MOUSE_DRAG_PX)) {
		begin();
	}
}

function onPointerUp(e: PointerEvent) {
	if (!gesture || e.pointerId !== gesture.pointerId) return;
	const g = end();
	if (!g?.dragging) return;

	ignoreClick();
	g.handlers.move(e.clientX, e.clientY);
	g.handlers.drop();
	land(g);
}

function onPointerCancel(e: PointerEvent) {
	if (e.pointerId === gesture?.pointerId) cancelDrag();
}

function onKeydown(e: KeyboardEvent) {
	if (e.key !== 'Escape' || !gesture?.dragging) return;
	// a dialog around the dragged element stays open
	e.preventDefault();
	e.stopImmediatePropagation();
	ignoreRelease();
	cancelDrag();
}

/** ignoreRelease drops the click of the button, which is still held. */
function ignoreRelease() {
	const stop = () => {
		window.removeEventListener('pointerup', release, true);
		window.removeEventListener('pointerdown', stop, true);
	};
	const release = () => {
		stop();
		ignoreClick();
	};
	window.addEventListener('pointerup', release, true);
	window.addEventListener('pointerdown', stop, true);
}

function onVisibilityChange() {
	if (document.hidden) cancelDrag();
}

function onContextMenu(e: Event) {
	// Android opens it by the long press, which begins the drag
	if (gesture?.touch) e.preventDefault();
}

function preventDefault(e: Event) {
	e.preventDefault();
}

/** ignoreClick drops the click, which follows the release of the pointer, so that a drop does not open the entry. */
function ignoreClick() {
	const ignore = (e: Event) => {
		e.preventDefault();
		e.stopImmediatePropagation();
	};
	window.addEventListener('click', ignore, true);
	window.setTimeout(() => window.removeEventListener('click', ignore, true), 0);
}

/** end removes everything of the gesture from the page except of the preview and returns it. */
function end(): Gesture | null {
	const g = gesture;
	if (!g) return null;

	gesture = null;
	window.clearTimeout(g.timer);
	cancelAnimationFrame(g.frame);
	document.documentElement.classList.remove('drag-active');
	try {
		document.documentElement.releasePointerCapture(g.pointerId);
	} catch {
		// it has not been captured or is gone already
	}
	window.removeEventListener('pointermove', onPointerMove);
	window.removeEventListener('pointerup', onPointerUp);
	window.removeEventListener('pointercancel', onPointerCancel);
	window.removeEventListener('keydown', onKeydown, true);
	document.removeEventListener('visibilitychange', onVisibilityChange);
	document.removeEventListener('contextmenu', onContextMenu, true);
	document.removeEventListener('dragstart', preventDefault, true);
	g.target?.removeEventListener('touchmove', onDragTouchMove as EventListener);
	return g;
}
