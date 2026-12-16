/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

// Run with: npm test (node strips the types itself, no further dependencies)
import assert from 'node:assert/strict';
import { beforeEach, describe, mock, test } from 'node:test';
import type { Capture, CaptureListener, RecorderDevices } from '../src/components/audiorecorder/session.ts';
import { levelCount, RecorderSession, settleMillis } from '../src/components/audiorecorder/session.ts';
import { encodeWAV, hasSound, levelOf, Resampler, speechRate, toPCM } from '../src/components/audiorecorder/wav.ts';

/** tone returns a sine of the frequency. */
function tone(hertz: number, rate: number, seconds: number): Float32Array {
	return Float32Array.from({ length: Math.round(rate * seconds) }, (_, i) =>
		Math.sin((2 * Math.PI * hertz * i) / rate)
	);
}

/** resample converts the samples in chunks of the size, like a microphone delivers them. */
function resample(samples: Float32Array, rate: number, size: number): Float32Array {
	const r = new Resampler(rate);
	const out: number[] = [];
	for (let i = 0; i < samples.length; i += size) out.push(...r.push(samples.subarray(i, i + size)));
	out.push(...r.flush());
	return Float32Array.from(out);
}

/** deviation is the largest difference, apart from the edges, where the filter has seen only a part of the tone. */
function deviation(a: Float32Array, b: Float32Array): number {
	let max = 0;
	for (let i = 100; i < Math.min(a.length, b.length) - 100; i++) max = Math.max(max, Math.abs(a[i] - b[i]));
	return max;
}

describe('resampler', () => {
	for (const rate of [8_000, 16_000, 22_050, 44_100, 48_000, 96_000]) {
		test(`keeps a tone from ${rate} Hz`, () => {
			const got = resample(tone(1000, rate, 1), rate, 1024);
			assert.ok(Math.abs(got.length - speechRate) <= 1, `length ${got.length}`);
			const off = deviation(got, tone(1000, speechRate, 1));
			assert.ok(off < 0.02, `deviation ${off}`);
		});
	}

	test('does not depend on the size of the chunks', () => {
		const samples = tone(440, 44_100, 0.5);
		const want = resample(samples, 44_100, samples.length);
		for (const size of [1, 7, 128, 1000]) {
			const got = resample(samples, 44_100, size);
			assert.equal(got.length, want.length);
			assert.ok(deviation(got, want) < 1e-6);
		}
	});

	test('removes what the lower rate cannot represent', () => {
		const got = resample(tone(12_000, 48_000, 1), 48_000, 1024);
		assert.ok(deviation(got, new Float32Array(got.length)) < 0.02);
	});

	test('of nothing is nothing', () => {
		assert.equal(resample(new Float32Array(), 48_000, 1024).length, 0);
	});
});

test('wav file', () => {
	const pcm = toPCM(Float32Array.of(0, 1, -1, 2, -2));
	assert.deepEqual([...pcm], [0, 32767, -32767, 32767, -32768]);

	const file = encodeWAV([pcm.slice(0, 2), pcm.slice(2)]);
	const view = new DataView(file.buffer);
	const text = (at: number) => String.fromCharCode(...file.slice(at, at + 4));
	assert.equal(file.length, 54);
	assert.deepEqual([text(0), text(8), text(12), text(36)], ['RIFF', 'WAVE', 'fmt ', 'data']);
	assert.deepEqual([view.getUint32(4, true), view.getUint32(40, true)], [46, 10]);
	assert.deepEqual(
		[view.getUint16(22, true), view.getUint32(24, true), view.getUint32(28, true)],
		[1, 16_000, 32_000]
	);
	assert.deepEqual(
		[0, 1, 2, 3, 4].map((i) => view.getInt16(44 + i * 2, true)),
		[...pcm]
	);
});

test('a muted microphone has no sound, the quietest room has', () => {
	assert.equal(hasSound([]), false);
	assert.equal(hasSound([new Int16Array(0), new Int16Array(1600)]), false);
	assert.equal(hasSound([new Int16Array(1600), Int16Array.of(0, 0, -1)]), true);
	assert.equal(hasSound([toPCM(new Float32Array(100).fill(0.00001))]), false);
	assert.equal(hasSound([toPCM(new Float32Array(100).fill(0.0001))]), true);
});

test('level', () => {
	assert.equal(levelOf(new Float32Array()), 0);
	assert.equal(levelOf(new Float32Array(10)), 0);
	assert.equal(levelOf(new Float32Array(10).fill(1)), 1);
	const quiet = levelOf(new Float32Array(10).fill(0.01));
	assert.ok(quiet > 0.2 && quiet < 0.8, `${quiet}`);
});

describe('session', () => {
	let listener: CaptureListener;
	let granted: (c: Capture) => void;
	let refused: (e: unknown) => void;
	let uploaded: (received: boolean) => void;
	let percent: (p: number) => void;
	let log: string[];
	let sound: Blob | undefined;
	let signal: AbortSignal;
	let session: RecorderSession;

	const tick = () => new Promise((resolve) => setImmediate(resolve));
	const capture: Capture = {
		finish: () => (log.push('finish'), sound),
		discard: () => void log.push('discard'),
	};

	beforeEach(() => {
		log = [];
		sound = new Blob(['sound']);
		const devices: RecorderDevices = {
			capture(l) {
				listener = l;
				log.push('capture');
				return new Promise((resolve, reject) => ([granted, refused] = [resolve, reject]));
			},
			upload(recording, p, s) {
				log.push(`upload ${recording.size}`);
				[percent, signal] = [p, s];
				return new Promise((resolve) => (uploaded = resolve));
			},
			activeChanged: (active) => void log.push(`active ${active}`),
		};
		session = new RecorderSession(devices);
	});

	async function record() {
		void session.start();
		granted(capture);
		await tick();
		assert.equal(session.state.status, 'recording');
	}

	test('records and uploads', async () => {
		void session.start();
		assert.equal(session.state.status, 'starting');
		granted(capture);
		await tick();

		for (let i = 1; i <= 100; i++) listener.progress(i / 10, i / 100);
		assert.equal(session.state.seconds, 10);
		assert.equal(session.state.levels.length, levelCount);
		assert.equal(session.state.levels.at(-1), 1);

		void session.finish();
		assert.equal(session.state.status, 'uploading');
		percent(40);
		assert.equal(session.state.percent, 40);
		assert.equal(session.active, true);
		uploaded(true);
		await tick();
		assert.equal(session.state.status, 'idle');
		// the microphone comes first, because the click of the user must reach it
		assert.deepEqual(log, ['capture', 'active true', 'finish', 'upload 5', 'active false']);
	});

	test('starts and finishes only once', async () => {
		await record();
		await session.start();
		void session.finish();
		void session.finish();
		assert.deepEqual(log, ['capture', 'active true', 'finish', 'upload 5']);
	});

	test('finishes by itself', async () => {
		session.maxSeconds = 3;
		await record();
		listener.progress(2.9, 0);
		assert.equal(session.state.status, 'recording');
		listener.progress(3, 0);
		assert.equal(session.state.status, 'uploading');
	});

	test('keeps what has been said, when the microphone is gone', async () => {
		await record();
		listener.ended();
		assert.equal(session.state.status, 'uploading');
	});

	test('discards', async () => {
		await record();
		session.discard();
		session.discard();
		assert.equal(session.state.status, 'idle');
		// a late sound of the former recording changes nothing
		listener.progress(5, 1);
		listener.ended();
		assert.equal(session.state.seconds, 0);
		assert.deepEqual(log, ['capture', 'active true', 'discard', 'active false']);
	});

	test('discards, while the browser asks for the permission', async () => {
		void session.start();
		session.discard();
		granted(capture);
		await tick();
		assert.equal(session.state.status, 'idle');
		assert.deepEqual(log, ['capture', 'active true', 'active false', 'discard']);
	});

	test('aborts the upload', async () => {
		await record();
		void session.finish();
		session.discard();
		assert.equal(signal.aborted, true);
		uploaded(false);
		await tick();
		assert.equal(session.state.status, 'idle');
	});

	test('uploads again after a failure', async () => {
		await record();
		void session.finish();
		uploaded(false);
		await tick();
		assert.deepEqual([session.state.status, session.state.error, session.state.retry], ['failed', 'upload', true]);
		void session.upload();
		assert.equal(session.state.status, 'uploading');
		assert.equal(session.state.retry, false);
		uploaded(true);
		await tick();
		assert.equal(session.state.status, 'idle');
		assert.deepEqual(log.slice(2), ['finish', 'upload 5', 'upload 5', 'active false']);
	});

	test('tells why it cannot record', async () => {
		for (const [name, want, detail] of [
			['NotAllowedError', 'notAllowed', ''],
			['SecurityError', 'insecureContext', ''],
			['OtherError', 'unknown', 'broken'],
		]) {
			void session.start();
			refused(new DOMException('broken', name));
			await tick();
			assert.deepEqual(
				[session.state.status, session.state.error, session.state.detail],
				['failed', want, detail]
			);
			assert.equal(session.state.retry, false);
			session.discard();
			assert.equal(session.state.status, 'idle');
		}
	});

	// the next button takes the place of the former one, so the second click of a double click hits it
	test('is not settled right after each step', async () => {
		let now = 10_000;
		const clock = mock.method(performance, 'now', () => now);
		try {
			assert.equal(session.settled, true, 'the first click must not wait');

			const steps: [string, () => unknown][] = [
				['starting', () => void session.start()],
				['recording', () => granted(capture)],
				['uploading', () => void session.finish()],
				['failed', () => uploaded(false)],
				['uploading', () => void session.upload()],
				['idle', () => session.discard()],
			];
			for (const [status, step] of steps) {
				step();
				await tick();
				assert.equal(session.state.status, status);
				assert.equal(session.settled, false, status);
				now += settleMillis - 1;
				assert.equal(session.settled, false, status);
				now += 1;
				assert.equal(session.settled, true, status);
			}
		} finally {
			clock.mock.restore();
		}
	});

	test('tells, that there was no sound', async () => {
		sound = undefined;
		await record();
		await session.finish();
		assert.deepEqual([session.state.status, session.state.error, session.state.retry], ['failed', 'silent', false]);
	});
});
