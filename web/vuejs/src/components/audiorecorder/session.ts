/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { shallowReactive } from 'vue';

/** CaptureListener is told, how a running capture proceeds. */
export interface CaptureListener {
	/** progress tells the length of the recording in seconds and the current level between 0 and 1. */
	progress(seconds: number, level: number): void;
	/** ended tells, that the microphone is gone. */
	ended(): void;
}

/** Capture is a running recording of the microphone. */
export interface Capture {
	/** finish stops and returns the recording, or nothing, if the microphone has delivered no sound. */
	finish(): Blob | undefined;
	/** discard stops and forgets the recording. */
	discard(): void;
}

/** RecorderDevices are the parts of the browser, which a session needs. */
export interface RecorderDevices {
	capture(listener: CaptureListener): Promise<Capture>;
	/**
	 * upload sends the recording and reports its progress in percent. It tells, whether the backend has received it,
	 * and ends early, if the signal is aborted.
	 */
	upload(recording: Blob, progress: (percent: number) => void, signal: AbortSignal): Promise<boolean>;
	/** activeChanged tells the backend, whether the recorder is active. */
	activeChanged(active: boolean): void;
}

/**
 * RecorderStatus is the current step: starting waits for the microphone, e.g. while the browser asks for the
 * permission. A failed recorder shows its error, until the user closes it.
 */
export type RecorderStatus = 'idle' | 'starting' | 'recording' | 'uploading' | 'failed';

export interface RecorderState {
	status: RecorderStatus;
	/** seconds is the length of the recording in whole seconds. */
	seconds: number;
	/** levels are the latest levels, the newest is the last. */
	levels: number[];
	/** percent is the progress of the upload. */
	percent: number;
	/** error is the name of the error, see the translations. */
	error: string;
	/** detail is the message of an unknown error. */
	detail: string;
	/** retry tells, whether the failed recording can be uploaded again. */
	retry: boolean;
}

/** levelCount is how many levels the state remembers, and levelMillis how long each of them lasts. */
export const levelCount = 16;
const levelMillis = 80;

/** settleMillis is how long a step ignores the clicks of the user, see RecorderSession.settled. */
export const settleMillis = 500;

/** errors maps the names of the errors of getUserMedia to the names of their translations. */
const errors: Record<string, string> = {
	NotAllowedError: 'notAllowed',
	NotFoundError: 'notFound',
	NotReadableError: 'notReadable',
	SecurityError: 'insecureContext',
	NotSupportedError: 'notSupported',
};

/**
 * RecorderSession is a recorder without its view, because the view may be replaced while it records: the backend
 * renders another layout, as soon as the recorder is active.
 */
export class RecorderSession {
	readonly state: RecorderState = shallowReactive({
		status: 'idle',
		seconds: 0,
		levels: [],
		percent: 0,
		error: '',
		detail: '',
		retry: false,
	});
	/** maxSeconds finishes a longer recording, zero does not limit it. */
	maxSeconds = 0;

	private readonly devices: RecorderDevices;
	private capture?: Capture;
	private recording?: Blob;
	private abort?: AbortController;
	/** turn is increased by each step of the user, so that a late answer to a former one is ignored. */
	private turn = 0;
	/** enteredAt is when the current step has begun. */
	private enteredAt = -Infinity;
	private levelUntil = 0;
	private peak = 0;

	constructor(devices: RecorderDevices) {
		this.devices = devices;
	}

	get active(): boolean {
		return this.state.status !== 'idle';
	}

	/**
	 * settled tells, whether a click is meant for the current step. The buttons of the steps take the place of each
	 * other, thus the second click of a double click hits the next one, e.g. it discards what has just been finished.
	 */
	get settled(): boolean {
		return performance.now() - this.enteredAt >= settleMillis;
	}

	/** start opens the microphone. It must be called directly from the click of the user. */
	async start(): Promise<void> {
		if (this.active) return;

		const turn = ++this.turn;
		this.levelUntil = 0;
		this.peak = 0;
		this.enter('starting', { seconds: 0, levels: [], percent: 0 });
		// the microphone first, because the click of the user must reach it
		const starting = this.devices.capture({
			progress: (seconds, level) => {
				if (turn === this.turn) this.progress(seconds, level);
			},
			ended: () => {
				if (turn === this.turn) void this.finish();
			},
		});
		this.devices.activeChanged(true);

		try {
			const capture = await starting;
			if (turn !== this.turn) {
				capture.discard();
				return;
			}

			this.capture = capture;
			this.enter('recording');
		} catch (e: any) {
			if (turn !== this.turn) return;

			const error = errors[e?.name];
			this.fail(error ?? 'unknown', error ? '' : String(e?.message || e));
		}
	}

	/** finish ends the recording and uploads it. */
	async finish(): Promise<void> {
		if (this.state.status !== 'recording') return;

		this.turn++;
		this.recording = this.capture?.finish();
		this.capture = undefined;
		if (!this.recording) {
			this.fail('silent');
			return;
		}

		await this.upload();
	}

	/** upload sends the finished recording, also once more after it failed. */
	async upload(): Promise<void> {
		if (!this.recording) return;

		const turn = ++this.turn;
		this.abort = new AbortController();
		this.enter('uploading', { percent: 0, retry: false });
		const received = await this.devices.upload(
			this.recording,
			(percent) => {
				if (turn === this.turn) this.state.percent = percent;
			},
			this.abort.signal
		);
		if (turn !== this.turn) return;

		if (!received) {
			this.fail('upload');
			this.state.retry = true;
			return;
		}

		this.reset();
	}

	/** discard ends whatever the recorder does and forgets the recording. */
	discard(): void {
		if (!this.active) return;

		this.turn++;
		this.capture?.discard();
		this.abort?.abort();
		this.reset();
	}

	private enter(status: RecorderStatus, changes: Partial<RecorderState> = {}): void {
		this.enteredAt = performance.now();
		Object.assign(this.state, { ...changes, status });
	}

	private progress(seconds: number, level: number): void {
		this.state.seconds = Math.floor(seconds);
		this.peak = Math.max(this.peak, level);
		if (seconds * 1000 >= this.levelUntil) {
			this.levelUntil = seconds * 1000 + levelMillis;
			this.state.levels = [...this.state.levels, this.peak].slice(-levelCount);
			this.peak = 0;
		}

		if (this.maxSeconds > 0 && seconds >= this.maxSeconds) void this.finish();
	}

	private fail(error: string, detail = ''): void {
		this.enter('failed', { error, detail, retry: false });
	}

	private reset(): void {
		this.capture = undefined;
		this.recording = undefined;
		this.abort = undefined;
		this.enter('idle');
		this.devices.activeChanged(false);
	}
}
