/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/** An entry larger than that is cut off in the preview, so that the user still sees, where to drop it. */
const MAX_WIDTH = 320;
const MAX_HEIGHT = 240;

/** LANDING_MS is the duration, in which the preview flies to its place. */
const LANDING_MS = 160;

/** Landing is the place, to which the preview flies. */
export interface Landing {
	el: HTMLElement;
	/** into tells, that the dragged element disappears in the other one, instead of standing there. */
	into?: boolean;
}

/**
 * DragPreview is the copy of the dragged element, which follows the pointer. It belongs to no component, so it stays,
 * while the server renders anew, and a clone does not react to anything.
 */
export class DragPreview {
	private readonly el: HTMLElement;
	private readonly offsetX: number;
	private readonly offsetY: number;

	/** lifted shows the source completely and above the page. The place, which it has left, must be shown elsewhere. */
	constructor(source: HTMLElement, x: number, y: number, lifted: boolean) {
		const rect = source.getBoundingClientRect();
		const width = lifted ? rect.width : Math.min(rect.width, MAX_WIDTH);
		const height = lifted ? rect.height : Math.min(rect.height, MAX_HEIGHT);
		// the pointer keeps its place within the preview, as far as that has not been cut off
		this.offsetX = Math.min(Math.max(x - rect.left, 0), width);
		this.offsetY = Math.min(Math.max(y - rect.top, 0), height);

		const copy = source.cloneNode(true) as HTMLElement;
		neutralize(source, copy);
		copy.style.width = rect.width + 'px';
		copy.style.height = rect.height + 'px';
		copy.style.margin = '0';

		this.el = document.createElement('div');
		this.el.className = lifted ? 'drag-preview lifted' : 'drag-preview';
		if (lifted) this.el.style.backgroundColor = backgroundOf(source);
		this.el.setAttribute('aria-hidden', 'true');
		this.el.style.width = width + 'px';
		this.el.style.height = height + 'px';
		// outside of its parents, the copy inherits nothing from them
		const style = getComputedStyle(source);
		this.el.style.color = style.color;
		this.el.style.font = style.font;
		this.el.style.direction = style.direction;
		this.el.style.textAlign = style.textAlign;
		this.el.append(copy);

		// the top layer is above any dialog and is not clipped, an old browser shows the preview by its z-index
		const popover = 'popover' in this.el;
		if (popover) this.el.setAttribute('popover', 'manual');
		this.moveTo(x, y);
		document.body.append(this.el);
		if (popover) (this.el as unknown as { showPopover(): void }).showPopover();
	}

	moveTo(x: number, y: number) {
		this.el.style.transform = `translate(${Math.round(x - this.offsetX)}px, ${Math.round(y - this.offsetY)}px)`;
	}

	remove() {
		this.el.remove();
	}

	/**
	 * flyTo moves the preview to the place, which is asked for after the page has been rendered, removes the preview and
	 * calls done.
	 */
	flyTo(target: () => Landing | null, done: () => void) {
		let landed = false;
		const land = () => {
			if (landed) return;
			landed = true;
			this.remove();
			done();
		};
		window.setTimeout(() => {
			const place = target();
			const rect = place?.el.getBoundingClientRect();
			if (!rect || !this.el.animate || window.matchMedia('(prefers-reduced-motion: reduce)').matches)
				return land();

			const to: Keyframe = { transform: `translate(${Math.round(rect.left)}px, ${Math.round(rect.top)}px)` };
			if (place!.into) {
				const left = rect.left + (rect.width - this.el.offsetWidth) / 2;
				const top = rect.top + (rect.height - this.el.offsetHeight) / 2;
				to.transform = `translate(${Math.round(left)}px, ${Math.round(top)}px) scale(0.2)`;
				to.opacity = 0;
			}
			const flight = this.el.animate([{ transform: this.el.style.transform }, to], {
				duration: LANDING_MS,
				easing: 'ease-out',
				fill: 'forwards',
			});
			flight.onfinish = land;
			flight.oncancel = land;
			// nothing is animated in a hidden tab
			window.setTimeout(land, 2 * LANDING_MS);
		}, 0);
	}
}

/** backgroundOf returns the color, which is seen behind the element, without any transparency. */
function backgroundOf(source: HTMLElement): string {
	for (let el: HTMLElement | null = source; el; el = el.parentElement) {
		const color = getComputedStyle(el).backgroundColor;
		// an opaque color is computed without its alpha, e.g. rgb(1, 2, 3) or color(srgb 0.1 0.2 0.3)
		if (color && color !== 'transparent' && !color.startsWith('rgba(') && !color.includes('/')) return color;
	}
	return 'Canvas';
}

/** neutralize removes from the copy, what would affect the page, and adds, what a clone does not contain. */
function neutralize(source: HTMLElement, copy: HTMLElement) {
	const from = source.querySelectorAll<HTMLElement>('*');
	copy.querySelectorAll<HTMLElement>('*').forEach((el, i) => {
		const original = from[i];
		if (el instanceof HTMLCanvasElement) {
			if (el.width > 0 && el.height > 0) el.getContext('2d')?.drawImage(original as HTMLCanvasElement, 0, 0);
		} else if (el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) {
			el.value = (original as HTMLTextAreaElement | HTMLSelectElement).value;
		}
	});

	for (const el of [
		copy,
		...copy.querySelectorAll<HTMLElement>('[id], [name], [data-draggable], [data-drag-handle]'),
	]) {
		el.removeAttribute('id');
		// a checked radio button would uncheck the original one of the same group
		el.removeAttribute('name');
		el.removeAttribute('data-draggable');
		el.removeAttribute('data-drag-handle');
	}
	// these would load or play again
	copy.querySelectorAll('iframe, object, embed, video, audio').forEach((el) => {
		el.removeAttribute('src');
		el.removeAttribute('srcdoc');
		el.removeAttribute('data');
		el.removeAttribute('autoplay');
		el.textContent = '';
	});
}
