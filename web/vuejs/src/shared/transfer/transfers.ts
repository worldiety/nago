/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { shallowRef } from 'vue';
import { endByBeacon, httpTransferApi } from './httpTransferApi';
import type { AddOptions, Clock, Failure, LocalSelection, Snapshot, Target } from './transferQueue';
import { TransferQueue } from './transferQueue';

/** interruptedKey keeps the names of the interrupted files, while the page is loaded again. */
const interruptedKey = 'nago.transfer.interrupted';

/** renderMillis is the shortest time between two updates of the progress. */
const renderMillis = 150;

const clock: Clock = {
	now: () => Date.now(),
	sleep: (millis, signal) =>
		new Promise((resolve) => {
			if (signal.aborted) {
				resolve();
				return;
			}

			const done = () => {
				clearTimeout(timer);
				signal.removeEventListener('abort', done);
				resolve();
			};
			const timer = setTimeout(done, millis);
			signal.addEventListener('abort', done);
		}),
};

function newToken(): string {
	return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
}

let scheduled: ReturnType<typeof setTimeout> | undefined;
let restarting = false;
let wakeLock: WakeLockSentinel | undefined;
let guarded = false;

/**
 * transferQueue belongs to the page and not to any component, so that the files are transferred, no matter what is
 * rendered in the meantime.
 */
export const transferQueue = new TransferQueue(httpTransferApi, clock, newToken, () => {
	scheduled ??= setTimeout(update, renderMillis);
});

/** transferSnapshot is the current progress. */
export const transferSnapshot = shallowRef<Snapshot>(transferQueue.snapshot());

function update(): void {
	scheduled = undefined;
	const snapshot = transferQueue.snapshot();
	transferSnapshot.value = snapshot;
	guard(snapshot.running && !snapshot.undecided);
}

/** guard keeps the page open and the computer awake, while files are on their way. */
function guard(needed: boolean): void {
	if (needed === guarded) return;

	guarded = needed;
	if (needed) {
		window.addEventListener('beforeunload', askBeforeUnload);
		document.addEventListener('visibilitychange', stayAwake);
		void stayAwake();
	} else {
		window.removeEventListener('beforeunload', askBeforeUnload);
		document.removeEventListener('visibilitychange', stayAwake);
		void wakeLock?.release().catch(() => undefined);
		wakeLock = undefined;
	}
}

function askBeforeUnload(event: BeforeUnloadEvent): void {
	if (restarting) return;

	event.preventDefault();
	event.returnValue = true; // for older browsers
}

/** stayAwake is only possible for a visible page. The browser forgets it, when the page gets hidden. */
async function stayAwake(): Promise<void> {
	if (document.visibilityState !== 'visible') return;

	try {
		const lock = await navigator.wakeLock?.request('screen');
		if (guarded) wakeLock = lock;
		else await lock?.release();
	} catch {
		// e.g. not allowed or the battery is low
	}
}

/** transferFiles sends the files to the backend and resolves with the number of the transferred ones. */
export function transferFiles(files: LocalSelection, target: Target, options?: AddOptions): Promise<number> {
	return transferQueue.add(files, target, options);
}

/** beforeRestart remembers the interrupted files, because the page is loaded again after a restart of the backend. */
export function beforeRestart(): void {
	restarting = true;
	const interrupted = transferQueue.unfinished(20);
	if (interrupted.paths.length === 0) return;

	try {
		sessionStorage.setItem(interruptedKey, JSON.stringify(interrupted));
	} catch {
		// the storage may be full or forbidden
	}
}

/** installTransfers has to be called once per page. */
export function installTransfers(): void {
	window.addEventListener('online', () => transferQueue.reconnect());
	window.addEventListener('pagehide', (event: PageTransitionEvent) => {
		if (!event.persisted) endByBeacon(transferQueue.tokens());
	});

	try {
		const stored = sessionStorage.getItem(interruptedKey);
		sessionStorage.removeItem(interruptedKey);
		if (!stored) return;

		const { paths, more } = JSON.parse(stored) as { paths: string[]; more: boolean };
		const failures: Failure[] = paths.map((path) => ({ path, problem: 'restarted' }));
		if (more) failures.push({ path: '', problem: 'moreRestarted' });
		transferQueue.refuse(...failures);
	} catch {
		// nothing to tell
	}
}
