import { DOCK_CONTAINER_ID } from '@/components/shared/dock';

type ScrollEvent = WheelEvent | TouchEvent;

// the element which had the focus before a dialog has been opened. The id is kept, because a rendering may replace
// the element while the dialog is open.
export interface DialogOpener {
	element: HTMLElement;
	id: string;
}

export class ModalManager {
	// containers which must stay interactive, even if a dialog is open: the notifications and the docks (see dock.ts)
	static readonly keepInteractiveSelector = `#ora-notifications, #${DOCK_CONTAINER_ID}`;

	// containers, in which the tab key is not trapped at all
	private static readonly untrappedSelector = '#ora-notifications';

	private static openModalCount = 0;

	// stack of visible dialog containers, the last one is the topmost dialog and the only one which may hold the focus
	private static readonly dialogStack: HTMLElement[] = [];

	// the shown overlays and notifications, which the user can dismiss, the last one is the topmost. They never hold the
	// focus and leave the page operable, thus they are not in the stack of the dialogs.
	private static readonly dismissableOverlays: symbol[] = [];

	// elements which have been made inert by us and must be restored, once no dialog is open anymore
	private static readonly inertElements = new Set<HTMLElement>();

	private static lastTouch: { x: number; y: number } | undefined;

	static onModalOpen(): void {
		if (ModalManager.openModalCount === 0) {
			document.body.style.overflow = 'hidden';
			addEventListener('wheel', ModalManager.onScrollAttempt, { capture: true, passive: false });
			addEventListener('touchmove', ModalManager.onScrollAttempt, { capture: true, passive: false });
			addEventListener('touchstart', ModalManager.onTouchStart, { capture: true, passive: true });
		}
		ModalManager.openModalCount++;
	}

	static onModalClose(): void {
		if (ModalManager.openModalCount === 0) return;

		ModalManager.openModalCount--;
		if (ModalManager.openModalCount === 0) {
			document.body.style.overflow = 'visible';
			removeEventListener('wheel', ModalManager.onScrollAttempt, { capture: true });
			removeEventListener('touchmove', ModalManager.onScrollAttempt, { capture: true });
			removeEventListener('touchstart', ModalManager.onTouchStart, { capture: true });
			ModalManager.lastTouch = undefined;
		}
	}

	// the element which had the focus before a dialog has been opened, e.g. the button which opened it.
	private static readonly openers = new WeakMap<HTMLElement, DialogOpener>();

	// registers the container as the topmost dialog. While it is the topmost dialog, the background is inert and the
	// tab order cycles within the container.
	// The currently focused element is remembered as the opener of the dialog, so that the focus can return to it
	// once the dialog closes. Pass the opener explicitly, if the dialog only replaces another dialog container.
	// Must be called before the focus is moved into the dialog.
	static pushDialog(container: HTMLElement, opener?: DialogOpener): void {
		if (!ModalManager.openers.has(container)) {
			const o = opener ?? ModalManager.currentOpener(container);
			if (o) ModalManager.openers.set(container, o);
		}

		ModalManager.removeFromStack(container);
		ModalManager.dialogStack.push(container);
		ModalManager.updateInert();
		ModalManager.updateFocusTrap();
	}

	// unregisters the dialog container. By default, the focus returns to the element which had the focus before the
	// dialog has been opened, unless something else took the focus in the meantime. Returns the opener, e.g. to
	// hand it over to a replacing dialog container.
	static popDialog(container: HTMLElement, returnFocus = true): DialogOpener | undefined {
		const opener = ModalManager.openers.get(container);
		ModalManager.openers.delete(container);
		if (!ModalManager.removeFromStack(container)) return opener;

		ModalManager.updateInert();
		ModalManager.updateFocusTrap();
		if (returnFocus && opener) ModalManager.returnFocus(opener, container);

		return opener;
	}

	private static currentOpener(container: HTMLElement): DialogOpener | undefined {
		const active = document.activeElement;
		if (active instanceof HTMLElement && active !== document.body && active.isConnected) {
			return container.contains(active) ? undefined : ModalManager.openerOf(active);
		}

		// the rendering, which shows the dialog, may also have replaced the opener, so that the focus is already lost
		const last = ModalManager.lastFocused;
		if (!last || container.contains(last.element)) return undefined;

		return last;
	}

	// returns the element, to which the focus returns. An element, which is only focusable by a click, like the
	// hidden input within the trigger of a picker, is replaced by its closest tabbable ancestor, i.e. the trigger.
	private static openerOf(el: HTMLElement): DialogOpener {
		let target = el;
		if (el.tabIndex < 0) {
			for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
				if (p.tabIndex >= 0 && p.matches(ModalManager.focusableSelector)) {
					target = p;
					break;
				}
			}
		}

		return { element: target, id: target.id };
	}

	// the element which had the focus most recently. It may already have been removed from the document.
	private static lastFocused: DialogOpener | undefined;

	// tracks the most recently focused element, because opening a dialog may replace the element which had the focus.
	static trackFocus(): void {
		document.addEventListener(
			'focusin',
			(e) => {
				if (e.target instanceof HTMLElement && e.target !== document.body) {
					ModalManager.lastFocused = ModalManager.openerOf(e.target);
				}
			},
			true
		);

		// Safari does not focus buttons on click, thus a pressed focusable element counts as focused as well. A press
		// elsewhere forgets the last focused element, so that a dialog does not return the focus to an outdated one.
		document.addEventListener(
			'pointerdown',
			(e) => {
				const target = e.target instanceof Element ? e.target.closest(ModalManager.focusableSelector) : null;
				ModalManager.lastFocused = target instanceof HTMLElement ? ModalManager.openerOf(target) : undefined;
			},
			true
		);
	}

	// moves the focus back to the opener, once the dialog has been removed. A rendering may have replaced the opener
	// in the meantime, thus it is looked up by its id, if the original element is gone.
	private static returnFocus(opener: DialogOpener, container: HTMLElement): void {
		setTimeout(() => {
			const active = document.activeElement;
			const focusLost = !active || active === document.body || !active.isConnected || container.contains(active);
			if (!focusLost) return; // someone else took the focus

			let elem: HTMLElement | null = opener.element.isConnected ? opener.element : null;
			if (!elem && opener.id) elem = document.getElementById(opener.id);
			if (!elem || (elem as HTMLButtonElement).disabled || elem.closest('[inert]')) return;

			// a dialog, which has been opened in the meantime, keeps the focus
			const top = ModalManager.topmostDialog();
			if (top && !top.contains(elem)) return;

			elem.focus({ preventScroll: true });
		});
	}

	private static focusTrapActive = false;

	private static updateFocusTrap(): void {
		const active = ModalManager.dialogStack.length > 0;
		if (active === ModalManager.focusTrapActive) return;

		ModalManager.focusTrapActive = active;
		if (active) {
			document.addEventListener('keydown', ModalManager.onTabKeydown, true);
		} else {
			document.removeEventListener('keydown', ModalManager.onTabKeydown, true);
		}
	}

	private static readonly focusableSelector = [
		'a[href]',
		'area[href]',
		'button',
		'input:not([type="hidden"])',
		'select',
		'textarea',
		'iframe',
		'audio[controls]',
		'video[controls]',
		'summary',
		'[contenteditable]:not([contenteditable="false"])',
		'[tabindex]',
	].join(',');

	// Moves the focus to the start of the dialog (the dialog itself or its title) without focusing an interactive
	// element. The element is made programmatically focusable (but not tabbable), thus the next tab key press or the
	// next screen reader navigation step starts at the top of the dialog.
	// The element is only focusable temporarily: once the focus leaves it, the tabindex is removed again. Otherwise,
	// VoiceOver treats the dialog as a focusable group and gets stuck at its boundary, when navigating backwards into
	// it from outside.
	static focusDialogStart(dialog: HTMLElement): void {
		const addedTabIndex = !dialog.hasAttribute('tabindex');
		if (addedTabIndex) dialog.setAttribute('tabindex', '-1');
		dialog.setAttribute('data-modal-focus-start', '');

		const release = () => {
			dialog.removeEventListener('blur', release);
			dialog.removeAttribute('data-modal-focus-start');
			if (addedTabIndex) dialog.removeAttribute('tabindex');
		};
		dialog.addEventListener('blur', release);

		dialog.focus({ preventScroll: true });
		if (document.activeElement !== dialog) release();
	}

	// returns all tabbable elements within the given root in document order.
	static getTabbableElements(root: Element): HTMLElement[] {
		return Array.from(root.querySelectorAll<HTMLElement>(ModalManager.focusableSelector)).filter(
			(el) =>
				el.tabIndex >= 0 &&
				!(el as HTMLButtonElement).disabled &&
				!el.closest('[inert]') &&
				el.getClientRects().length > 0
		);
	}

	// keeps the tab order cycling within the topmost dialog and the docks, which follow it in document order. Without
	// a dock, the tab order cycles within the dialog alone.
	private static onTabKeydown(e: KeyboardEvent): void {
		if (e.key !== 'Tab' || e.defaultPrevented) return;

		const container = ModalManager.topmostDialog();
		if (!container) return;

		const active = document.activeElement;
		if (active instanceof Element && active.closest(ModalManager.untrappedSelector)) return;

		const regions: HTMLElement[] = [container];
		const dock = document.getElementById(DOCK_CONTAINER_ID);
		if (dock) regions.push(dock);

		const tabbables = regions.flatMap((region) => ModalManager.getTabbableElements(region));
		if (tabbables.length === 0) {
			e.preventDefault();
			return;
		}

		const first = tabbables[0];
		const last = tabbables[tabbables.length - 1];
		const insideDialog = active instanceof Node && regions.some((region) => region.contains(active));

		if (!insideDialog) {
			e.preventDefault();
			(e.shiftKey ? last : first).focus();
		} else if (!tabbables.includes(active as HTMLElement)) {
			// the focus is on a non-tabbable element, e.g. the start of the dialog content. The browser would continue
			// with the neighbouring tabbable element in document order, which may be outside of the dialog and docks.
			e.preventDefault();
			ModalManager.neighbourTabbable(tabbables, active as Element, e.shiftKey).focus();
		} else if (e.shiftKey && active === first) {
			e.preventDefault();
			last.focus();
		} else if (!e.shiftKey && active === last) {
			e.preventDefault();
			first.focus();
		}
	}

	// returns the next (or previous) tabbable element relative to the given element in document order and wraps
	// around at the ends. Tabbable descendants of the element count as following it.
	private static neighbourTabbable(tabbables: HTMLElement[], el: Element, backwards: boolean): HTMLElement {
		const follows = (t: HTMLElement) => !!(el.compareDocumentPosition(t) & Node.DOCUMENT_POSITION_FOLLOWING);

		if (backwards) {
			for (let i = tabbables.length - 1; i >= 0; i--) {
				if (!follows(tabbables[i])) return tabbables[i];
			}
			return tabbables[tabbables.length - 1];
		}

		return tabbables.find(follows) ?? tabbables[0];
	}

	private static removeFromStack(container: HTMLElement): boolean {
		const idx = ModalManager.dialogStack.indexOf(container);
		if (idx < 0) return false;

		ModalManager.dialogStack.splice(idx, 1);
		return true;
	}

	// only the topmost dialog may hold the focus, all other dialogs are in the background.
	static isTopmostDialog(container: HTMLElement): boolean {
		return ModalManager.topmostDialog() === container;
	}

	// registers an overlay, which the user can dismiss, as the topmost one.
	static pushOverlay(overlay: symbol): void {
		ModalManager.removeOverlay(overlay);
		ModalManager.dismissableOverlays.push(overlay);
	}

	static removeOverlay(overlay: symbol): void {
		const idx = ModalManager.dismissableOverlays.indexOf(overlay);
		if (idx >= 0) ModalManager.dismissableOverlays.splice(idx, 1);
	}

	// tells, whether the overlay is the one to dismiss next. An open dialog comes first, it blocks everything behind it.
	static isTopmostOverlay(overlay: symbol): boolean {
		const overlays = ModalManager.dismissableOverlays;
		return ModalManager.dialogStack.length === 0 && overlays[overlays.length - 1] === overlay;
	}

	private static topmostDialog(): HTMLElement | undefined {
		return ModalManager.dialogStack[ModalManager.dialogStack.length - 1];
	}

	// makes everything except the topmost dialog (and its ancestors) inert, so that neither the keyboard nor
	// assistive technologies can reach the background.
	private static updateInert(): void {
		ModalManager.inertElements.forEach((el) => (el.inert = false));
		ModalManager.inertElements.clear();

		const top = ModalManager.topmostDialog();
		if (!top) return;

		let current: HTMLElement = top;
		while (current.parentElement && current !== document.body) {
			for (const sibling of current.parentElement.children) {
				if (!(sibling instanceof HTMLElement) || sibling === current || sibling.inert) continue;
				if (sibling.matches(ModalManager.keepInteractiveSelector)) continue;
				if (['SCRIPT', 'STYLE', 'LINK', 'TEMPLATE'].includes(sibling.tagName)) continue;

				sibling.inert = true;
				ModalManager.inertElements.add(sibling);
			}

			current = current.parentElement;
		}
	}

	private static onTouchStart(e: TouchEvent): void {
		const t = e.touches[0];
		ModalManager.lastTouch = t ? { x: t.clientX, y: t.clientY } : undefined;
	}

	// prevents scrolling of the background, e.g. by the mouse wheel or touch gestures. Scrolling is only allowed, if
	// the event happens within the topmost dialog and an element between the event target and the dialog can still
	// scroll in the requested direction. Otherwise, the browser would chain the scroll to the background.
	private static onScrollAttempt(e: ScrollEvent): void {
		if (!e.cancelable) return;

		// keep pinch-to-zoom working
		if (e instanceof WheelEvent ? e.ctrlKey : e.touches.length > 1) return;

		const target = e.target;
		if (!(target instanceof Element)) {
			e.preventDefault();
			return;
		}

		if (target.closest(ModalManager.keepInteractiveSelector)) return;

		// without any dialog, e.g. for an overlay which disallows background scrolling, only the body is locked
		const boundary = ModalManager.topmostDialog() ?? document.body;
		if (!boundary.contains(target) || !ModalManager.canScrollWithin(target, boundary, e)) {
			e.preventDefault();
		}
	}

	private static scrollDelta(e: ScrollEvent): { dx: number; dy: number } {
		if (e instanceof WheelEvent) {
			return e.shiftKey && e.deltaX === 0 ? { dx: e.deltaY, dy: 0 } : { dx: e.deltaX, dy: e.deltaY };
		}

		const t = e.touches[0];
		if (!t) return { dx: 0, dy: 0 };

		const previous = ModalManager.lastTouch;
		ModalManager.lastTouch = { x: t.clientX, y: t.clientY };
		if (!previous) return { dx: 0, dy: 0 };

		// moving the finger up scrolls down
		return { dx: previous.x - t.clientX, dy: previous.y - t.clientY };
	}

	private static canScrollWithin(target: Element, boundary: HTMLElement, e: ScrollEvent): boolean {
		const { dx, dy } = ModalManager.scrollDelta(e);
		if (dx === 0 && dy === 0) return true;

		for (let el: Element | null = target; el && el !== boundary.parentElement; el = el.parentElement) {
			const style = getComputedStyle(el);

			if (dy !== 0 && /(auto|scroll|overlay)/.test(style.overflowY) && el.scrollHeight > el.clientHeight) {
				if (dy < 0 && el.scrollTop > 0) return true;
				if (dy > 0 && Math.ceil(el.scrollTop + el.clientHeight) < el.scrollHeight) return true;
			}

			if (dx !== 0 && /(auto|scroll|overlay)/.test(style.overflowX) && el.scrollWidth > el.clientWidth) {
				// scrollLeft is negative or zero in rtl layouts, thus compare absolute values
				const left = Math.abs(el.scrollLeft);
				if (dx < 0 && left > 0) return true;
				if (dx > 0 && Math.ceil(left + el.clientWidth) < el.scrollWidth) return true;
			}
		}

		return false;
	}
}

ModalManager.trackFocus();
