/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { scrollSpeed } from '@/components/shared/drag/dragRules';

/** RAMP_SECONDS is how long the scrolling takes to reach its speed, so that a drag across an edge does not jump. */
const RAMP_SECONDS = 0.4;

/**
 * DragScroll scrolls, while the pointer of a drag is close to the edge of a scroller: the innermost one, which can still
 * scroll in that direction, and finally the page.
 */
export class DragScroll {
	private last = performance.now();
	private since = 0;
	private readonly point: () => { x: number; y: number };

	/** point returns the position of the pointer. */
	constructor(point: () => { x: number; y: number }) {
		this.point = point;
	}

	/** step is called with each frame. */
	step(now: number) {
		// a frame may be late, e.g. in a hidden tab, but the content must not jump
		const seconds = Math.min(now - this.last, 50) / 1000;
		this.last = now;

		const { x, y } = this.point();
		const ramp = Math.min((this.since + seconds) / RAMP_SECONDS, 1);
		this.since = scrollAt(x, y, ramp * seconds) ? this.since + seconds : 0;
	}
}

/** scrollAt scrolls by the given share of a second and tells, whether the pointer is at any edge. */
function scrollAt(x: number, y: number, seconds: number): boolean {
	const inside = document.elementFromPoint(
		Math.min(Math.max(x, 0), window.innerWidth - 1),
		Math.min(Math.max(y, 0), window.innerHeight - 1)
	);
	let atEdge = false;
	for (let el: Element | null = inside; el; el = el.parentElement) {
		const page = el === document.scrollingElement;
		const style = getComputedStyle(el);
		const canX = el.scrollWidth > el.clientWidth + 1 && (page || /auto|scroll/.test(style.overflowX));
		const canY = el.scrollHeight > el.clientHeight + 1 && (page || /auto|scroll/.test(style.overflowY));
		if (!canX && !canY) continue;

		// only the visible part has edges, which the pointer can reach
		const rect = page ? { left: 0, top: 0, right: Infinity, bottom: Infinity } : el.getBoundingClientRect();
		const dx = canX ? scrollSpeed(x, Math.max(rect.left, 0), Math.min(rect.right, window.innerWidth)) : 0;
		const dy = canY ? scrollSpeed(y, Math.max(rect.top, 0), Math.min(rect.bottom, window.innerHeight)) : 0;
		if (dx === 0 && dy === 0) continue;

		atEdge = true;
		const left = el.scrollLeft;
		const top = el.scrollTop;
		el.scrollLeft += wholePixels(dx * seconds);
		el.scrollTop += wholePixels(dy * seconds);
		if (el.scrollLeft !== left || el.scrollTop !== top) break;
	}
	return atEdge;
}

/** wholePixels rounds away from zero, because a browser drops a fraction of a pixel and would never start. */
function wholePixels(d: number): number {
	return d > 0 ? Math.ceil(d) : Math.floor(d);
}
