/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/** speechRate is the sample rate of the recordings. Speech recognition works with 16 kHz, more only costs space. */
export const speechRate = 16_000;

/** phases is how fine the positions between two samples are resolved. */
const phases = 256;
/** crossings is how many zero crossings of the sinc function the filter covers to each side. */
const crossings = 8;

/**
 * Resampler converts a stream of samples to another rate. The microphone delivers the rate of the sound card, and not
 * every browser converts it. Frequencies, which the lower rate cannot represent, are filtered out, otherwise they
 * would return as noise.
 */
export class Resampler {
	private readonly ratio: number;
	/** half is how many samples the filter needs to each side. */
	private readonly half: number;
	private readonly table: Float32Array;
	/** pending are the samples, which the following ones still need, the first is the sample number start. */
	private pending: Float32Array;
	private start: number;
	private received = 0;
	private produced = 0;

	constructor(from: number, to: number = speechRate) {
		this.ratio = from / to;
		// leave some room for the filter, which is not infinitely steep
		const cutoff = Math.min(1, to / from) * 0.92;
		this.half = Math.ceil(crossings / cutoff);
		this.table = filterTable(this.half, cutoff);
		// silence before the first sample
		this.pending = new Float32Array(this.half);
		this.start = -this.half;
	}

	/** push returns the samples, which are complete by now. */
	push(input: Float32Array): Float32Array {
		this.received += input.length;
		return this.convert(input, Infinity);
	}

	/** flush returns the remaining samples at the end of the stream. */
	flush(): Float32Array {
		return this.convert(new Float32Array(this.half + 1), Math.ceil(this.received / this.ratio));
	}

	private convert(input: Float32Array, limit: number): Float32Array {
		const samples = new Float32Array(this.pending.length + input.length);
		samples.set(this.pending);
		samples.set(input, this.pending.length);

		const taps = 2 * this.half;
		const out: number[] = [];
		const end = this.start + samples.length;
		while (this.produced < limit) {
			const position = this.produced * this.ratio;
			const center = Math.floor(position);
			if (center + this.half >= end) break;

			const row = Math.round((position - center) * phases) * taps;
			const first = center - this.half + 1 - this.start;
			let sum = 0;
			for (let k = 0; k < taps; k++) sum += samples[first + k] * this.table[row + k];
			out.push(sum);
			this.produced++;
		}

		const keep = Math.max(0, Math.floor(this.produced * this.ratio) - this.half + 1 - this.start);
		this.pending = samples.slice(Math.min(keep, samples.length));
		this.start += Math.min(keep, samples.length);

		return Float32Array.from(out);
	}
}

/** filterTable returns a windowed sinc filter for each phase. */
function filterTable(half: number, cutoff: number): Float32Array {
	const taps = 2 * half;
	const table = new Float32Array((phases + 1) * taps);
	for (let phase = 0; phase <= phases; phase++) {
		let sum = 0;
		for (let k = 0; k < taps; k++) {
			const distance = k - half + 1 - phase / phases;
			const x = Math.PI * cutoff * distance;
			const sinc = x === 0 ? 1 : Math.sin(x) / x;
			const window = Math.abs(distance) >= half ? 0 : 0.5 + 0.5 * Math.cos((Math.PI * distance) / half);
			table[phase * taps + k] = sinc * window;
			sum += sinc * window;
		}

		for (let k = 0; k < taps; k++) table[phase * taps + k] /= sum;
	}

	return table;
}

/** toPCM converts samples between -1 and 1 to 16 bit. */
export function toPCM(samples: Float32Array): Int16Array {
	return Int16Array.from(samples, (s) => Math.max(-32768, Math.min(32767, Math.round(s * 32767))));
}

/**
 * hasSound tells, whether there is anything to hear. A muted microphone delivers nothing but zeros, which models like
 * Voxtral turn into words nobody has said, e.g. "Thank you.". Even the quietest room contains some noise, and speech can
 * be hardly louder, so that a threshold would only lose it.
 */
export function hasSound(chunks: Int16Array[]): boolean {
	return chunks.some((chunk) => chunk.some((sample) => sample !== 0));
}

/** encodeWAV returns a WAV file with a single channel. */
export function encodeWAV(chunks: Int16Array[], rate: number = speechRate): Uint8Array {
	const bytes = chunks.reduce((sum, c) => sum + c.length, 0) * 2;
	const view = new DataView(new ArrayBuffer(44 + bytes));
	const text = (offset: number, s: string) => {
		for (let i = 0; i < s.length; i++) view.setUint8(offset + i, s.charCodeAt(i));
	};

	text(0, 'RIFF');
	view.setUint32(4, 36 + bytes, true);
	text(8, 'WAVEfmt ');
	view.setUint32(16, 16, true);
	view.setUint16(20, 1, true); // PCM
	view.setUint16(22, 1, true); // channels
	view.setUint32(24, rate, true);
	view.setUint32(28, rate * 2, true);
	view.setUint16(32, 2, true);
	view.setUint16(34, 16, true);
	text(36, 'data');
	view.setUint32(40, bytes, true);

	let offset = 44;
	for (const chunk of chunks) {
		for (let i = 0; i < chunk.length; i++, offset += 2) view.setInt16(offset, chunk[i], true);
	}

	return new Uint8Array(view.buffer);
}

/** levelOf returns the loudness of the samples between 0 and 1, as a bar shows it: quiet speech is clearly visible. */
export function levelOf(samples: Float32Array): number {
	if (samples.length === 0) return 0;

	let sum = 0;
	for (const s of samples) sum += s * s;
	const db = 10 * Math.log10(sum / samples.length + 1e-10);
	// from the noise of a quiet room to loud speech
	return Math.max(0, Math.min(1, (db + 60) / 50));
}
