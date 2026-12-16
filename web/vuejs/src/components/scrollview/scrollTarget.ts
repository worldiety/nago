/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

// A scroll view scrolls only its own container to its target. Element.scrollIntoView is no option, because it also
// scrolls every container around it and the page.

/** Span is the extent of a box along one axis, e.g. from its left to its right edge. */
export interface Span {
	start: number;
	end: number;
}

/** isWithin tells if the target is entirely visible in the container, apart from the rounding of a pixel. */
export function isWithin(container: Span, target: Span): boolean {
	return target.start >= container.start - 1 && target.end <= container.end + 1;
}

/** alignDelta returns the distance to scroll, so that the target sits at the start or at the end of the container. */
export function alignDelta(container: Span, target: Span, alignStart: boolean): number {
	return alignStart ? target.start - container.start : target.end - container.end;
}

/**
 * nearestDelta returns the shortest distance to scroll, so that the target is visible, like the alignment "nearest"
 * of Element.scrollIntoView. It is zero, if the target is visible or fills the container.
 */
export function nearestDelta(container: Span, target: Span): number {
	const before = target.start < container.start;
	const after = target.end > container.end;
	if (before === after) return 0;

	const larger = target.end - target.start > container.end - container.start;
	return alignDelta(container, target, before !== larger);
}
