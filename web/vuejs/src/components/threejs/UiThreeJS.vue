<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import * as THREE from 'three';
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js';
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { AssetLoader, sameOrigin } from '@/components/gostrict/assets';
import { type ProgramHandle, startProgram } from '@/components/gostrict/run';
import type { Session } from '@/components/gostrict/session';
import { frameCSS } from '@/components/shared/frame';
import { AudioHost } from '@/components/threejs/audio';
import { ThreeJS } from '@/shared/proto/nprotoc_gen';

const props = defineProps<{
	ui: ThreeJS;
}>();

const rootRef = ref<HTMLDivElement | null>(null);

const frameStyles = computed<string>(() => frameCSS(props.ui.frame).join(';'));

let handle: ProgramHandle | null = null;
let renderer: THREE.WebGLRenderer | null = null;
// canvas is created for each start, because a canvas, whose context has been released, gets no new one
let canvas: HTMLCanvasElement | null = null;
let shown: { scene: THREE.Scene; camera: THREE.Camera } | null = null;
let assets: AssetLoader | null = null;
let audio: AudioHost | null = null;

function render() {
	if (renderer && shown) renderer.render(shown.scene, shown.camera);
}

// start runs the program. A new version of the program takes over the state of the running one, if it has the same
// structure, unless fresh is set: then the program starts from the beginning, e.g. with new arguments.
async function start(fresh: boolean) {
	const previous = fresh ? null : (handle?.session.takeOver() ?? null);
	stop();
	const root = rootRef.value;
	if (!root || !props.ui.program?.bundle) return;

	const c = document.createElement('canvas');
	c.tabIndex = 0;
	c.className = 'block w-full h-full outline-hidden';
	root.appendChild(c);
	canvas = c;

	const transparent = props.ui.transparent ?? false;
	const r = new THREE.WebGLRenderer({ canvas: c, antialias: props.ui.antialias ?? false, alpha: transparent });
	// without a background of the scene, the page shows through the canvas
	if (transparent) r.setClearColor(0x000000, 0);
	renderer = r;
	let session: Session | null = null;
	const loader = new AssetLoader((type, values) => session?.emit(type, values));
	assets = loader;
	const sounds = new AudioHost(loader);
	audio = sounds;

	// host is the object, which the bindings of package lib/three call
	const host = {
		width: 0,
		height: 0,
		audio: sounds,
		show(scene: THREE.Scene, camera: THREE.Camera) {
			if (renderer === r) shown = { scene, camera };
		},
		shadows(on: boolean) {
			r.shadowMap.enabled = on;
		},
		loadTexture(url: string): THREE.Texture {
			const tex = new THREE.Texture();
			tex.colorSpace = THREE.SRGBColorSpace;
			// the bitmap is already upside down, as WebGL needs it
			tex.flipY = false;
			const img = loader.image(url, true);
			const apply = () => {
				tex.image = img.bitmap;
				tex.needsUpdate = true;
				if (!session?.animated) render();
			};
			if (img.bitmap) apply();
			else img.users.push(apply);
			return tex;
		},
		loadModel(url: string): THREE.Group {
			const group = new THREE.Group();
			try {
				new GLTFLoader().load(
					sameOrigin(url).href,
					(gltf) => {
						if (renderer !== r) return;
						group.add(gltf.scene);
						loader.loaded(url);
					},
					undefined,
					(e) => loader.failed(url, e)
				);
			} catch (e) {
				queueMicrotask(() => loader.failed(url, e));
			}
			return group;
		},
	};

	const h = await startProgram({
		id: props.ui.id ?? '',
		program: props.ui.program,
		root,
		input: c,
		libs: { THREE },
		host,
		resize(width, height, dpr) {
			host.width = width;
			host.height = height;
			r.setPixelRatio(dpr);
			r.setSize(width, height, false);
		},
		render,
		attached(s) {
			session = s;
		},
		previous,
		// a stop or a later start has released the renderer of this start
		alive: () => renderer === r,
	});
	if (renderer !== r) {
		// unmounted or restarted while the program was loading, which has released the renderer
		h?.stop();
		return;
	}
	handle = h;
	// the inputs may have changed, while the program was loading
	h?.inputs(props.ui.program?.inputs?.value ?? []);
}

// dispose releases the GPU resources of the scene, because a browser keeps only a few WebGL contexts
function dispose(scene: THREE.Scene) {
	scene.traverse((o) => {
		const mesh = o as THREE.Mesh;
		mesh.geometry?.dispose();
		const materials = Array.isArray(mesh.material) ? mesh.material : mesh.material ? [mesh.material] : [];
		for (const m of materials) {
			for (const v of Object.values(m)) {
				if (v instanceof THREE.Texture) v.dispose();
			}
			m.dispose();
		}
	});
	if (scene.background instanceof THREE.Texture) scene.background.dispose();
}

function stop() {
	handle?.stop();
	handle = null;
	if (shown) dispose(shown.scene);
	shown = null;
	audio?.dispose();
	audio = null;
	assets?.dispose();
	assets = null;
	if (renderer) {
		renderer.dispose();
		renderer.forceContextLoss();
	}
	renderer = null;
	canvas?.remove();
	canvas = null;
}

onMounted(() => start(true));
onUnmounted(stop);

// Other arguments or another id start the program from the beginning, with the arguments and the channel of the
// id. A new version of the program, e.g. after an edit, or another antialiasing or transparency replaces the running
// one and takes over its state, if the arguments and the id stay. Other inputs apply to the running program. A render
// of nago, which changes nothing of it, keeps the program and its state.
watch(
	[
		() => props.ui.id ?? '',
		() => props.ui.program?.args ?? '',
		() => `${props.ui.program?.bundle}|${props.ui.program?.init}|${props.ui.antialias}|${props.ui.transparent}`,
		() => (props.ui.program?.inputs?.value ?? []).join(','),
	],
	([id, args, version, inputs], [oldID, oldArgs, oldVersion, oldInputs]) => {
		if (id !== oldID || args !== oldArgs) {
			start(true);
		} else if (version !== oldVersion) {
			start(false);
		} else if (inputs !== oldInputs) {
			handle?.inputs(props.ui.program?.inputs?.value ?? []);
		}
	}
);
</script>

<template>
	<div :id="ui.id" ref="rootRef" :style="frameStyles" class="relative overflow-hidden"></div>
</template>
