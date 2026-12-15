/*
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/**
 * The sound of three.js for the programs of package lib/three. A program runs synchronously and may call each function
 * at any time, so this adds to three.js, what a program can not do itself:
 *
 *   - A browser allows no sound, before the user has used the page. The first click or key releases it.
 *   - Audio.play of three.js needs a loaded buffer, here it waits for it and for the release.
 *   - Audio.play of three.js does nothing, while the sound plays, so playOnce plays overlapping effects.
 *   - A value, which the browser refuses with an exception, e.g. a negative distance, would stop the program. It is
 *     limited to the valid range, and a number, which is not finite, is ignored.
 */
import * as THREE from 'three';
import type { AssetLoader } from '@/components/gostrict/assets';

// maxBytes limits the size of a file, because its samples take many times more memory, after they are decoded.
const maxBytes = 16 << 20;

// maxOnce limits the overlapping effects of a program.
const maxOnce = 32;

// grace is how long in milliseconds a sound may start, before the browser has really released the sound after a click,
// so that the click, which releases it, is heard as well.
const grace = 1000;

/** SoundBuffer is the handle of the samples of a sound. */
export interface SoundBuffer {
	// data is null, until the sound is loaded
	data: AudioBuffer | null;
}

type Sound = THREE.Audio<AudioNode>;

/** Voice is what the host knows of a sound in addition to three.js. */
interface Voice {
	buffer: SoundBuffer | null;
	// waiting is true from a play until the sound is loaded and released
	waiting: boolean;
	// once are the running effects of playOnce
	once: Set<AudioBufferSourceNode>;
}

/** Positional moves with its object for the effects of playOnce, too. three.js only moves it, while it plays itself. */
class Positional extends THREE.PositionalAudio {
	once: Set<AudioBufferSourceNode> | null = null;

	updateMatrixWorld(force?: boolean) {
		// three.js skips the panner of a silent sound only, if the sound has a playback control
		const own = this as { hasPlaybackControl: boolean };
		const control = own.hasPlaybackControl;
		if (this.once?.size) own.hasPlaybackControl = false;
		super.updateMatrixWorld(force);
		own.hasPlaybackControl = control;
	}
}

// The hosts, which use sound. They share the audio context of three.js, because a browser allows only a few of them.
const hosts = new Set<AudioHost>();
const gestures = ['pointerdown', 'pointerup', 'click', 'keydown'];
let resumedAt = -Infinity;

function context(): AudioContext {
	// the types of three.js name its own class, but it returns the one of the browser
	return THREE.AudioContext.getContext() as unknown as AudioContext;
}

// wake releases the sound, if the page is visible and the user has used it.
function wake() {
	const ctx = context();
	if (ctx.state === 'running' || hosts.size === 0 || document.hidden) return;
	// an attempt without a gesture only leaves a warning in the console
	if (navigator.userActivation?.hasBeenActive === false) return;
	resumedAt = performance.now();
	ctx.resume().catch(() => {});
}

function stateChanged() {
	if (context().state === 'running') {
		for (const h of hosts) h.released();
	} else {
		// e.g. a suspension of an earlier program, which has ended just before this one has started
		wake();
	}
}

function visibilityChanged() {
	if (document.hidden) {
		resumedAt = -Infinity;
		context()
			.suspend()
			.catch(() => {});
	} else {
		wake();
	}
}

function enter(h: AudioHost) {
	hosts.add(h);
	if (hosts.size > 1) return;
	for (const g of gestures) window.addEventListener(g, wake, { capture: true, passive: true });
	document.addEventListener('visibilitychange', visibilityChanged);
	context().addEventListener('statechange', stateChanged);
	wake();
}

function leave(h: AudioHost) {
	if (!hosts.delete(h) || hosts.size > 0) return;
	for (const g of gestures) window.removeEventListener(g, wake, { capture: true });
	document.removeEventListener('visibilitychange', visibilityChanged);
	const ctx = context();
	ctx.removeEventListener('statechange', stateChanged);
	resumedAt = -Infinity;
	// a running context keeps the audio device busy
	ctx.suspend().catch(() => {});
}

function audible(): boolean {
	return context().state === 'running' || performance.now() - resumedAt < grace;
}

// limit returns the value within the range or null for a number, which is not finite.
function limit(v: number, min: number, max = Number.MAX_SAFE_INTEGER): number | null {
	return Number.isFinite(v) ? Math.min(max, Math.max(min, v)) : null;
}

/**
 * AudioHost holds the sounds of one run of a program. A sound of a former run, e.g. in the state, which a new version of
 * the program has taken over, stays silent.
 */
export class AudioHost {
	private readonly loader: Pick<AssetLoader, 'bytes' | 'loaded' | 'failed'>;
	private readonly buffers = new Map<string, SoundBuffer>();
	private readonly voices = new Map<Sound, Voice>();
	private readonly listeners: THREE.AudioListener[] = [];
	private once = 0;
	private closed = false;

	constructor(loader: Pick<AssetLoader, 'bytes' | 'loaded' | 'failed'>) {
		this.loader = loader;
	}

	listener(): THREE.AudioListener {
		// the first use creates the audio context, so a program without sound has none
		if (!this.closed) enter(this);
		const l = new THREE.AudioListener();
		this.listeners.push(l);
		return l;
	}

	setMasterVolume(l: THREE.AudioListener, volume: number) {
		const v = limit(volume, 0);
		if (v !== null) l.setMasterVolume(v);
	}

	sound(l: THREE.AudioListener, positional: boolean): Sound {
		const once = new Set<AudioBufferSourceNode>();
		let s: Sound;
		if (positional) {
			const p = new Positional(l);
			p.once = once;
			s = p;
		} else {
			s = new THREE.Audio(l);
		}
		this.voices.set(s, { buffer: null, waiting: false, once });
		return s;
	}

	/**
	 * load returns the handle of the sound at the URL and loads it once.
	 */
	load(url: string): SoundBuffer {
		let b = this.buffers.get(url);
		if (b) {
			// a program, which asks again, gets the event again
			if (b.data) this.loader.loaded(url);
			return b;
		}
		b = { data: null };
		this.buffers.set(url, b);
		this.decode(url, b).catch((e) => this.loader.failed(url, e));
		return b;
	}

	private async decode(url: string, b: SoundBuffer) {
		const bytes = await this.loader.bytes(url, maxBytes);
		if (this.closed) return;
		enter(this);
		let data: AudioBuffer;
		try {
			data = await context().decodeAudioData(bytes);
		} catch {
			// the reason of the browser is empty or names only the function
			throw new Error('the browser can not decode the sound');
		}
		if (this.closed) return;
		b.data = data;
		this.released();
		this.loader.loaded(url);
	}

	setBuffer(s: Sound, b: SoundBuffer) {
		const v = this.voices.get(s);
		if (!v) return;
		v.buffer = b;
		this.start(s, v);
	}

	play(s: Sound) {
		const v = this.voices.get(s);
		if (!v || s.isPlaying) return;
		v.waiting = true;
		this.start(s, v);
	}

	/**
	 * released starts the sounds, which wait for the browser or their buffer.
	 */
	released() {
		for (const [s, v] of this.voices) this.start(s, v);
	}

	private start(s: Sound, v: Voice) {
		const data = v.buffer?.data;
		if (!v.waiting || !data || !audible()) return;
		v.waiting = false;
		if (s.buffer !== data) {
			// a paused sound does not continue within another buffer
			s.stop();
			s.setBuffer(data);
		}
		s.play();
	}

	playOnce(s: Sound) {
		const v = this.voices.get(s);
		const data = v?.buffer?.data;
		// an effect without speed would never end
		if (!v || !data || !audible() || this.once >= maxOnce || s.playbackRate <= 0) return;
		const src = context().createBufferSource();
		src.buffer = data;
		src.playbackRate.value = s.playbackRate;
		// the output of the sound has its volume and its position
		src.connect(s.getOutput());
		src.onended = () => this.end(v, src);
		v.once.add(src);
		this.once++;
		src.start();
	}

	private end(v: Voice, src: AudioBufferSourceNode) {
		if (!v.once.delete(src)) return;
		this.once--;
		src.onended = null;
		src.disconnect();
	}

	pause(s: Sound) {
		const v = this.voices.get(s);
		if (!v) return;
		v.waiting = false;
		s.pause();
	}

	stop(s: Sound) {
		const v = this.voices.get(s);
		if (!v) return;
		v.waiting = false;
		s.stop();
		for (const src of [...v.once]) {
			src.stop();
			this.end(v, src);
		}
	}

	isPlaying(s: Sound): boolean {
		return s.isPlaying || !!this.voices.get(s)?.waiting;
	}

	setLoop(s: Sound, on: boolean) {
		s.setLoop(on);
	}

	setVolume(s: Sound, volume: number) {
		const v = limit(volume, 0);
		if (v === null) return;
		if (s.isPlaying || this.voices.get(s)?.once.size) {
			s.setVolume(v);
		} else {
			// without the transition of three.js, a sound, which starts now, would begin too loud
			s.gain.gain.value = v;
		}
	}

	setPlaybackRate(s: Sound, rate: number) {
		const v = limit(rate, 0, 16);
		if (v !== null) s.setPlaybackRate(v);
	}

	setRefDistance(s: THREE.PositionalAudio, distance: number) {
		const v = limit(distance, 0);
		if (v !== null) s.setRefDistance(v);
	}

	setRolloffFactor(s: THREE.PositionalAudio, factor: number) {
		const v = limit(factor, 0);
		if (v !== null) s.setRolloffFactor(v);
	}

	setDistanceModel(s: THREE.PositionalAudio, model: string) {
		if (model === 'linear' || model === 'inverse' || model === 'exponential') s.setDistanceModel(model);
	}

	setMaxDistance(s: THREE.PositionalAudio, distance: number) {
		// the browser refuses 0
		const v = limit(distance, 1e-6);
		if (v !== null) s.setMaxDistance(v);
	}

	setDirectionalCone(s: THREE.PositionalAudio, inner: number, outer: number, gain: number) {
		const i = limit(inner, 0, 360);
		const o = limit(outer, 0, 360);
		const g = limit(gain, 0, 1);
		if (i !== null && o !== null && g !== null) s.setDirectionalCone(i, o, g);
	}

	analyser(s: Sound, size: number): THREE.AudioAnalyser {
		const n = 2 ** Math.ceil(Math.log2(Math.min(32768, Math.max(32, size))));
		return new THREE.AudioAnalyser(s, n);
	}

	dispose() {
		if (this.closed) return;
		this.closed = true;
		for (const s of this.voices.keys()) this.stop(s);
		for (const l of this.listeners) l.gain.disconnect();
		this.voices.clear();
		this.buffers.clear();
		leave(this);
	}
}
