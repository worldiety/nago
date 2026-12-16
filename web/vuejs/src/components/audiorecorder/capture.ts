/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import { encodeWAV, hasSound, levelOf, Resampler, speechRate, toPCM } from '@/components/audiorecorder/wav';
import type { Capture, CaptureListener } from '@/components/audiorecorder/session';

/** batch is how many samples the audio thread collects, before it hands them over. */
const batch = 1024;

/** processor runs in the audio thread and hands over the samples of the microphone, mixed down to one channel. */
const processor = `
class NagoCapture extends AudioWorkletProcessor {
	constructor() {
		super();
		this.samples = new Float32Array(${batch});
		this.length = 0;
	}
	process(inputs) {
		const channels = inputs[0];
		if (!channels || channels.length === 0) return true;
		for (let i = 0; i < channels[0].length; i++) {
			let sum = 0;
			for (const channel of channels) sum += channel[i];
			this.samples[this.length++] = sum / channels.length;
			if (this.length === this.samples.length) {
				this.port.postMessage(this.samples);
				this.length = 0;
			}
		}
		return true;
	}
}
registerProcessor('nago-capture', NagoCapture);
`;

/**
 * startCapture opens the microphone and records it. Call it directly from the click of the user, because Safari starts
 * the sound only there. It fails with the errors of getUserMedia.
 */
export async function startCapture(listener: CaptureListener): Promise<Capture> {
	if (!navigator.mediaDevices?.getUserMedia) {
		throw new DOMException(
			'no access to the microphone',
			window.isSecureContext ? 'NotSupportedError' : 'SecurityError'
		);
	}

	// before the first await, see above
	const context = new AudioContext();
	const resume = () => void context.resume().catch(() => undefined);
	resume();

	let stream: MediaStream;
	try {
		stream = await navigator.mediaDevices.getUserMedia({
			audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true },
		});
	} catch (e) {
		void context.close();
		throw e;
	}

	const close = () => {
		stream.getTracks().forEach((track) => track.stop());
		if (context.state !== 'closed') void context.close();
	};

	try {
		const resampler = new Resampler(context.sampleRate);
		const chunks: Int16Array[] = [];
		let length = 0;
		let closed = false;
		const keep = (samples: Float32Array) => {
			if (samples.length === 0) return;
			chunks.push(toPCM(samples));
			length += samples.length;
		};

		const source = context.createMediaStreamSource(stream);
		const tap = await createTap(context, (samples) => {
			if (closed) return;
			keep(resampler.push(samples));
			listener.progress(length / speechRate, levelOf(samples));
		});
		source.connect(tap);
		// nothing is processed without a way to the speakers, but the tap stays silent
		tap.connect(context.destination);

		// e.g. the headset has been unplugged: what has been said until then is kept
		stream.getAudioTracks().forEach((track) => (track.onended = () => !closed && listener.ended()));
		// iOS interrupts the sound e.g. for a call. Nobody waits for it, so that the user can always discard.
		context.onstatechange = () => {
			if (!closed && context.state !== 'running') resume();
		};
		if (context.state !== 'running') resume();

		return {
			finish() {
				closed = true;
				close();
				keep(resampler.flush());
				return hasSound(chunks) ? new Blob([encodeWAV(chunks)], { type: 'audio/wav' }) : undefined;
			},
			discard() {
				closed = true;
				close();
			},
		};
	} catch (e) {
		close();
		throw e;
	}
}

/** createTap returns a node, which hands over the samples it receives. */
async function createTap(context: AudioContext, onSamples: (samples: Float32Array) => void): Promise<AudioNode> {
	if (context.audioWorklet) {
		const url = URL.createObjectURL(new Blob([processor], { type: 'text/javascript' }));
		try {
			await context.audioWorklet.addModule(url);
			const node = new AudioWorkletNode(context, 'nago-capture');
			node.port.onmessage = (e) => onSamples(e.data);
			return node;
		} catch (e) {
			console.warn('the audio worklet is not available, e.g. due to a content security policy', e);
		} finally {
			URL.revokeObjectURL(url);
		}
	}

	// deprecated, but it needs no script of its own
	const node = context.createScriptProcessor(batch * 4, 1, 1);
	node.onaudioprocess = (e) => onSamples(e.inputBuffer.getChannelData(0).slice());
	return node;
}
