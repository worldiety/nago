/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/** quietMillis is for how long nothing else must happen, before a rendering is requested again. */
export const quietMillis = 200;

/**
 * RenderingCatchUp ensures, that a discarded rendering is not the last one.
 *
 * A rendering is outdated and thus discarded, if it answers an older request than the last one. However, the backend only
 * renders, if a request has changed something. If the last request changes nothing, e.g. because it repeats the one before,
 * the discarded rendering has been the only one with the change. The page would show the former tree, whose callbacks the
 * backend does not know anymore, so that the next click would be lost.
 */
export class RenderingCatchUp {
	private readonly lastRID: () => number;
	private readonly request: (rid: number) => void;
	private timer: ReturnType<typeof setTimeout> | undefined;

	/**
	 * @param lastRID returns the id of the last request.
	 * @param request lets the backend render with the given id, even if nothing has changed.
	 */
	constructor(lastRID: () => number, request: (rid: number) => void) {
		this.lastRID = lastRID;
		this.request = request;
	}

	/** discarded tells, that the page does not show a rendering, because it is outdated. */
	discarded(): void {
		this.settled();
		const rid = this.lastRID();
		this.timer = setTimeout(() => {
			// somebody still types or drags, so the answer would likely be outdated as well
			if (this.lastRID() !== rid) this.discarded();
			else this.request(rid);
		}, quietMillis);
	}

	/**
	 * settled tells, that nothing is missing anymore. Any rendering, which arrives after a discarded one, contains its
	 * changes, even if the backend has made it on its own.
	 */
	settled(): void {
		clearTimeout(this.timer);
		this.timer = undefined;
	}
}
