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
import { beforeEach, describe, test } from 'node:test';
import * as THREE from 'three';
import { AudioHost } from '../src/components/threejs/audio.ts';

/** Param is an AudioParam, which refuses the same values as a browser. */
class Param {
	value: number;
	constructor(value = 0) {
		this.value = value;
	}
	setTargetAtTime(v: number) {
		if (!Number.isFinite(v)) throw new TypeError('non-finite');
		this.value = v;
	}
	linearRampToValueAtTime(v: number) {
		this.setTargetAtTime(v);
	}
}

class Node {
	outputs = new Set<Node>();
	connect(n: Node) {
		this.outputs.add(n);
	}
	disconnect(n?: Node) {
		if (n) this.outputs.delete(n);
		else this.outputs.clear();
	}
}

class Gain extends Node {
	gain = new Param(1);
}

class Panner extends Node {
	positionX = new Param();
	positionY = new Param();
	positionZ = new Param();
	orientationX = new Param();
	orientationY = new Param();
	orientationZ = new Param();
	distanceModel = 'inverse';
	coneInnerAngle = 360;
	coneOuterAngle = 360;
	#ref = 1;
	#max = 10000;
	#rolloff = 1;
	#gain = 0;
	get refDistance() {
		return this.#ref;
	}
	set refDistance(v: number) {
		if (!(v >= 0)) throw new RangeError('refDistance');
		this.#ref = v;
	}
	get maxDistance() {
		return this.#max;
	}
	set maxDistance(v: number) {
		if (!(v > 0)) throw new RangeError('maxDistance');
		this.#max = v;
	}
	get rolloffFactor() {
		return this.#rolloff;
	}
	set rolloffFactor(v: number) {
		if (!(v >= 0)) throw new RangeError('rolloffFactor');
		this.#rolloff = v;
	}
	get coneOuterGain() {
		return this.#gain;
	}
	set coneOuterGain(v: number) {
		if (!(v >= 0 && v <= 1)) throw new RangeError('coneOuterGain');
		this.#gain = v;
	}
}

class Source extends Node {
	buffer: unknown = null;
	loop = false;
	playbackRate = new Param(1);
	detune = new Param();
	onended: (() => void) | null = null;
	offset = -1;
	running = false;
	start(_when = 0, offset = 0) {
		this.offset = offset;
		this.running = true;
	}
	stop() {
		if (this.offset < 0) throw new Error('not started');
		this.running = false;
	}
	/** end is the natural end of the sound. */
	end() {
		this.running = false;
		this.onended?.();
	}
}

class Analyser extends Node {
	#size = 2048;
	frequencyBinCount = 1024;
	get fftSize() {
		return this.#size;
	}
	set fftSize(v: number) {
		if (v < 32 || v > 32768 || Math.log2(v) % 1 !== 0) throw new RangeError('fftSize');
		this.#size = v;
		this.frequencyBinCount = v / 2;
	}
	getByteFrequencyData(a: Uint8Array) {
		a.fill(7);
	}
}

/** Context is an audio context, which resumes only after the user has used the page, like the one of a browser. */
class Context extends EventTarget {
	state = 'suspended';
	currentTime = 0;
	destination = new Node();
	listener = { setPosition() {}, setOrientation() {} };
	sources: Source[] = [];
	createGain = () => new Gain();
	createPanner = () => new Panner();
	createAnalyser = () => new Analyser();
	createBufferSource() {
		const s = new Source();
		this.sources.push(s);
		return s;
	}
	async decodeAudioData(b: ArrayBuffer) {
		if (b.byteLength === 0) throw null;
		return { duration: b.byteLength };
	}
	async resume() {
		await null;
		if (!page.used) return;
		this.#set('running');
	}
	async suspend() {
		await null;
		this.#set('suspended');
	}
	#set(state: string) {
		if (this.state === state) return;
		this.state = state;
		this.dispatchEvent(new Event('statechange'));
	}
	get running() {
		return this.sources.filter((s) => s.running);
	}
}

/** page is the browser with its window and its document. */
const page = { used: false, window: new EventTarget(), document: Object.assign(new EventTarget(), { hidden: false }) };
const define = (name: string, value: unknown) =>
	Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
define('window', page.window);
define('document', page.document);
define('navigator', {
	get userActivation() {
		return { hasBeenActive: page.used };
	},
});

const settle = () => new Promise((r) => setTimeout(r, 0));

async function use(type = 'pointerdown') {
	page.used = true;
	page.window.dispatchEvent(new Event(type));
}

async function hide(hidden: boolean) {
	page.document.hidden = hidden;
	page.document.dispatchEvent(new Event('visibilitychange'));
	await settle();
}

/** Files is the loader of the assets, whose files arrive, when the test says so. */
class Files {
	events: string[] = [];
	open = new Map<string, { done(b: ArrayBuffer): void; fail(e: Error): void }>();
	bytes(url: string) {
		return new Promise<ArrayBuffer>((done, fail) => this.open.set(url, { done, fail }));
	}
	loaded(url: string) {
		this.events.push('loaded ' + url);
	}
	failed(url: string, e: unknown) {
		this.events.push(`failed ${url}: ${(e as Error).message}`);
	}
	async arrive(url: string, size = 10) {
		this.open.get(url)!.done(new ArrayBuffer(size));
		await settle();
	}
}

let ctx: Context;
let files: Files;
let host: AudioHost;

beforeEach(() => {
	host?.dispose();
	page.used = false;
	page.document.hidden = false;
	ctx = new Context();
	THREE.AudioContext.setContext(ctx as never);
	files = new Files();
	host = new AudioHost(files);
});

/** ready returns a sound with a loaded buffer on a page, which the user has used. */
async function ready(positional = false) {
	const l = host.listener();
	const s = host.sound(l, positional);
	host.setBuffer(s, host.load('a.mp3'));
	await files.arrive('a.mp3');
	await use();
	await settle();
	assert.equal(ctx.state, 'running');
	return s;
}

describe('play', () => {
	test('waits for the buffer and for the user', async () => {
		const s = host.sound(host.listener(), false);
		host.play(s);
		// the order of the calls does not matter
		host.setLoop(s, true);
		host.setBuffer(s, host.load('a.mp3'));
		assert.equal(host.isPlaying(s), true);
		await files.arrive('a.mp3');
		assert.deepEqual(files.events, ['loaded a.mp3']);
		assert.equal(ctx.sources.length, 0);

		await use();
		await settle();
		assert.equal(ctx.running.length, 1);
		assert.equal(ctx.running[0].loop, true);
		assert.equal(s.isPlaying, true);
	});

	test('waits for the buffer on a page, which the user has used', async () => {
		page.used = true;
		const s = host.sound(host.listener(), false);
		host.setBuffer(s, host.load('a.mp3'));
		host.play(s);
		await settle();
		assert.equal(ctx.state, 'running');
		assert.equal(ctx.sources.length, 0);
		await files.arrive('a.mp3');
		assert.equal(ctx.running.length, 1);
	});

	test('does not restart a running sound, but an ended one', async () => {
		const s = await ready();
		host.play(s);
		host.play(s);
		assert.equal(ctx.sources.length, 1);
		ctx.sources[0].end();
		assert.equal(host.isPlaying(s), false);
		host.play(s);
		assert.equal(ctx.sources.length, 2);
	});

	test('stop and pause end the waiting', async () => {
		const l = host.listener();
		const a = host.sound(l, false);
		const b = host.sound(l, false);
		for (const s of [a, b]) {
			host.setBuffer(s, host.load('a.mp3'));
			host.play(s);
		}
		host.stop(a);
		host.pause(b);
		await files.arrive('a.mp3');
		await use();
		await settle();
		assert.equal(ctx.sources.length, 0);
		assert.equal(host.isPlaying(a), false);
	});

	test('continues after a pause, but starts another buffer from the beginning', async () => {
		const s = await ready();
		host.play(s);
		ctx.currentTime = 3;
		host.pause(s);
		assert.equal(ctx.running.length, 0);
		host.play(s);
		assert.equal(ctx.sources[1].offset, 3);
		ctx.currentTime = 5;
		host.pause(s);
		host.setBuffer(s, host.load('b.mp3'));
		await files.arrive('b.mp3', 20);
		host.play(s);
		assert.equal(ctx.sources[2].offset, 0);
		assert.deepEqual(ctx.sources[2].buffer, { duration: 20 });
	});
});

describe('playOnce', () => {
	test('overlaps with itself up to a limit', async () => {
		const s = await ready();
		for (let i = 0; i < 40; i++) host.playOnce(s);
		assert.equal(ctx.running.length, 32);
		assert.equal(host.isPlaying(s), false);
		ctx.sources[0].end();
		host.playOnce(s);
		host.playOnce(s);
		assert.equal(ctx.running.length, 32);
		host.stop(s);
		assert.equal(ctx.running.length, 0);
		host.playOnce(s);
		assert.equal(ctx.running.length, 1);
	});

	test('is skipped until the sound is loaded and released', async () => {
		const s = host.sound(host.listener(), false);
		host.setBuffer(s, host.load('a.mp3'));
		host.playOnce(s);
		await files.arrive('a.mp3');
		host.playOnce(s);
		await use();
		await settle();
		assert.equal(ctx.sources.length, 0);
	});

	test('is heard for the click, which releases the sound', async () => {
		const s = host.sound(host.listener(), false);
		host.setBuffer(s, host.load('a.mp3'));
		await files.arrive('a.mp3');
		use();
		// the context still starts, while the program handles the click
		assert.equal(ctx.state, 'suspended');
		host.playOnce(s);
		assert.equal(ctx.running.length, 1);
	});

	test('follows the position of its object', async () => {
		const s = (await ready(true)) as THREE.PositionalAudio;
		const mesh = new THREE.Group();
		mesh.add(s);
		const x = () => (s.panner as unknown as Panner).positionX.value;
		mesh.position.x = 4;
		mesh.updateMatrixWorld();
		assert.equal(x(), 0, 'a silent sound needs no position');
		host.playOnce(s);
		mesh.updateMatrixWorld();
		assert.equal(x(), 4);
		assert.ok(ctx.running[0].outputs.has(s.panner as unknown as Node));
		ctx.running[0].end();
		mesh.position.x = 5;
		mesh.updateMatrixWorld();
		assert.equal(x(), 4);
		host.play(s);
		mesh.updateMatrixWorld();
		assert.equal(x(), 5);
	});
});

describe('page', () => {
	test('a program without sound creates no context', () => {
		THREE.AudioContext.setContext(undefined as never);
		const silent = new AudioHost(files);
		silent.dispose();
		assert.doesNotThrow(() => use());
		THREE.AudioContext.setContext(ctx as never);
	});

	test('pauses, while it is hidden', async () => {
		const s = await ready();
		host.play(s);
		await hide(true);
		assert.equal(ctx.state, 'suspended');
		host.playOnce(s);
		assert.equal(ctx.sources.length, 1);
		await hide(false);
		assert.equal(ctx.state, 'running');
		assert.equal(ctx.sources[0].running, true);
	});

	test('ends the sounds with the component', async () => {
		const s = await ready();
		host.play(s);
		host.playOnce(s);
		const l = host.listener();
		host.dispose();
		assert.equal(ctx.running.length, 0);
		assert.equal((l.gain as unknown as Node).outputs.size, 0);
		await settle();
		assert.equal(ctx.state, 'suspended');
		// a late call of the former state of the program does nothing
		host.play(s);
		host.playOnce(s);
		await use();
		await settle();
		assert.equal(ctx.running.length, 0);
		assert.equal(ctx.state, 'suspended');
	});

	test('the next program continues right away', async () => {
		const former = await ready();
		host.dispose();
		host = new AudioHost(files);
		const s = host.sound(host.listener(), false);
		host.setBuffer(s, host.load('a.mp3'));
		host.play(s);
		host.play(former);
		await files.arrive('a.mp3');
		await settle();
		assert.equal(ctx.state, 'running');
		assert.equal(ctx.running.length, 1);
	});

	test('a second component keeps its sound', async () => {
		const other = new AudioHost(files);
		const s = other.sound(other.listener(), false);
		await ready();
		other.setBuffer(s, other.load('b.mp3'));
		await files.arrive('b.mp3');
		other.play(s);
		host.dispose();
		await settle();
		assert.equal(ctx.state, 'running');
		assert.equal(ctx.running.length, 1);
		other.dispose();
	});

	test('a sound, which arrives after the end, is dropped', async () => {
		host.listener();
		host.load('a.mp3');
		host.dispose();
		await files.arrive('a.mp3');
		assert.deepEqual(files.events, []);
	});
});

describe('load', () => {
	test('loads a URL once and reports it again', async () => {
		const a = host.load('a.mp3');
		assert.equal(host.load('a.mp3'), a);
		await files.arrive('a.mp3');
		host.load('a.mp3');
		assert.deepEqual(files.events, ['loaded a.mp3', 'loaded a.mp3']);
	});

	test('reports, what fails', async () => {
		host.load('a.mp3');
		host.load('b.txt');
		files.open.get('a.mp3')!.fail(new Error('HTTP 404'));
		await files.arrive('b.txt', 0);
		assert.deepEqual(files.events, [
			'failed a.mp3: HTTP 404',
			'failed b.txt: the browser can not decode the sound',
		]);
	});
});

test('no value of a program throws', async () => {
	const l = host.listener();
	const s = host.sound(l, true) as THREE.PositionalAudio;
	const p = s.panner as unknown as Panner;
	for (const v of [NaN, Infinity, -Infinity, -1, 0, 1e300]) {
		host.setMasterVolume(l, v);
		host.setVolume(s, v);
		host.setPlaybackRate(s, v);
		host.setRefDistance(s, v);
		host.setRolloffFactor(s, v);
		host.setMaxDistance(s, v);
		host.setDirectionalCone(s, v, v, v);
		for (const n of [s.gain.gain.value, s.playbackRate, p.refDistance, p.rolloffFactor, p.maxDistance]) {
			assert.ok(Number.isFinite(n) && n >= 0, `${v} became ${n}`);
		}
	}
	assert.equal(s.playbackRate, 16);
	host.setDistanceModel(s, 'nothing');
	assert.equal(p.distanceModel, 'inverse');
	host.setDistanceModel(s, 'linear');
	assert.equal(p.distanceModel, 'linear');
	for (const [size, want] of [
		[-5, 32],
		[0, 32],
		[100, 128],
		[256, 256],
		[2147483647, 32768],
	]) {
		assert.equal(host.analyser(s, size).analyser.fftSize, want);
	}
	assert.equal(host.analyser(s, 64).getAverageFrequency(), 7);
});
