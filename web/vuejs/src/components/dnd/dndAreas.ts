/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { shallowRef } from 'vue';
import { pressForDrag } from '@/components/shared/drag/dragGesture';
import { type DropArea, dropTarget, keepsPointer } from '@/components/shared/drag/dragRules';

/** DnDArea is a drag and drop area on the page. Its properties may change with each rendering, also during a drag. */
export interface DnDArea extends DropArea {
	/** drop is called with the id of the area, which has been dropped here. */
	drop(id: string): void;
}

const areas = new Map<Element, DnDArea>();

/** dropTargetArea is the area below the pointer during a drag, and whether it accepts the dragged one. */
export const dropTargetArea = shallowRef<{ area: DnDArea; allowed: boolean } | null>(null);

/** registerArea makes the area known as a target. It returns the function, which removes it. */
export function registerArea(el: HTMLElement, area: DnDArea): () => void {
	areas.set(el, area);
	return () => {
		areas.delete(el);
		if (dropTargetArea.value?.area === area) setTarget(null);
	};
}

/** pressArea begins the drag of an area by the press of a pointer on it. */
export function pressArea(e: PointerEvent, el: HTMLElement, area: DnDArea) {
	// a view within the area, e.g. the grabber of a slider, has handled the press itself, if it has prevented the default
	if (!area.canDrag || e.defaultPrevented || keepsPointer(e.target as Element | null, el)) return;

	// a rendering may use this area for another id, while the user drags
	const dragId = area.id;
	pressForDrag(e, el, {
		move: (x, y) => setTarget(dropTarget(areasAt(x, y), dragId)),
		drop: () => {
			const target = dropTargetArea.value;
			setTarget(null);
			if (target?.allowed) target.area.drop(dragId);
		},
		cancel: () => setTarget(null),
	});
}

/** areasAt returns the areas at a point of the window from the innermost to the outermost. */
function areasAt(x: number, y: number): DnDArea[] {
	const path: DnDArea[] = [];
	for (let el = document.elementFromPoint(x, y); el; el = el.parentElement) {
		const area = areas.get(el);
		if (area) path.push(area);
	}
	return path;
}

function setTarget(target: { area: DnDArea; allowed: boolean } | null) {
	const last = dropTargetArea.value;
	if (last?.area === target?.area && last?.allowed === target?.allowed) return;
	dropTargetArea.value = target;
	// the cursor tells it as well, also in an area, which is covered by the preview
	document.documentElement.classList.toggle('drag-forbidden', target?.allowed === false);
}
