// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package gostrict_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"go.wdy.de/nago/pkg/gostrict"
	"go.wdy.de/nago/pkg/gostrict/lib/three"
)

// TestThree runs a three.js program natively and in goja with the native scene graph as host, which receives the
// handles back through goja, and compares the scenes.
func TestThree(t *testing.T) {
	b := compile(t, "internal/examples/spin")
	run := func(e gostrict.Engine, host gostrict.Funcs) string {
		in, err := e.Load(context.Background(), b, host)
		if err != nil {
			t.Fatal(err)
		}
		var n int32
		if err := gostrict.Call(context.Background(), in, "Setup", []any{16.0 / 9}, &n); err != nil {
			t.Fatal(err)
		}
		if n != 13 {
			t.Fatalf("got %d meshes", n)
		}
		if err := gostrict.Call(context.Background(), in, "Frame", []any{1.5}); err != nil {
			t.Fatal(err)
		}
		return three.Dump()
	}

	want := run(nativeEngine("spin"), nil)
	for name, e := range map[string]gostrict.Engine{"goja": goEngine, "vm": vmEngine} {
		if got := run(e, three.Host()); got != want {
			t.Fatalf("the scenes differ\nnative:\n%s\n%s:\n%s", want, name, got)
		}
	}
	if !strings.Contains(want, "Mesh pos=[") || strings.Count(want, "\n") != 16 {
		t.Fatalf("unexpected scene:\n%s", want)
	}
	t.Log("\n" + want)
}

// TestThreeInstances loads two instances of a program, whose package variables hold handles of the host: each
// instance has a scene of its own, like in a browser, so that the second shows the same scene as the first.
func TestThreeInstances(t *testing.T) {
	b := compile(t, "internal/examples/spin")
	run := func(e gostrict.Engine) string {
		in, err := e.Load(context.Background(), b, three.Host())
		if err != nil {
			t.Fatal(err)
		}
		var n int32
		if err := gostrict.Call(context.Background(), in, "Setup", []any{16.0 / 9}, &n); err != nil {
			t.Fatal(err)
		}
		if err := gostrict.Call(context.Background(), in, "Frame", []any{1.5}); err != nil {
			t.Fatal(err)
		}
		return three.Dump()
	}
	// the native engine shares the variables of the Go package, so the first instance of each engine is the reference
	for name, e := range map[string]gostrict.Engine{"goja": goEngine, "vm": vmEngine} {
		want := run(e)
		if got := run(e); got != want || strings.Count(want, "\n") != 16 {
			t.Fatalf("the second instance of %s shows another scene\nfirst:\n%s\nsecond:\n%s", name, want, got)
		}
	}
}

// fakeThree is a minimal three.js in goja: its objects keep, what the native scene graph of lib/three keeps.
const fakeThree = `(function () {
	class Vec { constructor(x, y, z) { this.x = x; this.y = y; this.z = z; } set(x, y, z) { this.x = x; this.y = y; this.z = z; } setScalar(s) { this.set(s, s, s); } }
	class Color { constructor(c) { this.hex = c; } setHex(c) { this.hex = c; } }
	class Object3D {
		constructor(kind) { this.kind = kind; this.children = []; this.position = new Vec(0, 0, 0); this.rotation = new Vec(0, 0, 0); this.scale = new Vec(1, 1, 1); this.name = ''; this.visible = true; }
		add(c) { this.children.push(c); }
		remove(c) { this.children = this.children.filter((x) => x !== c); }
		lookAt() {}
	}
	const THREE = {
		Scene: class extends Object3D { constructor() { super('Scene'); } },
		Color,
		PerspectiveCamera: class extends Object3D { constructor() { super('Camera'); } updateProjectionMatrix() {} },
		Group: class extends Object3D { constructor() { super('Group'); } },
		Mesh: class extends Object3D { constructor(g, m) { super('Mesh'); this.material = m; } },
		DirectionalLight: class extends Object3D { constructor() { super('DirectionalLight'); } },
		AmbientLight: class extends Object3D { constructor() { super('AmbientLight'); } },
		BoxGeometry: class {}, SphereGeometry: class {}, TorusKnotGeometry: class {},
		MeshStandardMaterial: class { constructor(o) { this.color = new Color(o.color); } },
	};
	let shown = null;
	const dump = (o) => [o.kind, [o.position.x, o.position.y, o.position.z], [o.rotation.x, o.rotation.y, o.rotation.z], o.scale.x, o.material ? o.material.color.hex : -1, o.name, !o.visible, o.children.map(dump)];
	return { THREE, host: { show(s) { shown = s; } }, dump: () => dump(shown) };
})()`

// TestThreeBindings runs the program with the bindings of lib/three in goja against a fake three.js and compares
// the scene with the native scene graph.
func TestThreeBindings(t *testing.T) {
	b := compile(t, "internal/examples/spin")
	ctx := context.Background()

	// goja with the native implementation builds a fresh native scene, while the package variables of the native
	// engine are shared with other tests
	in, err := goEngine.Load(ctx, b, three.Host())
	if err != nil {
		t.Fatal(err)
	}
	var n int32
	if err := gostrict.Call(ctx, in, "Setup", []any{16.0 / 9}, &n); err != nil {
		t.Fatal(err)
	}
	if err := gostrict.Call(ctx, in, "Frame", []any{1.5}); err != nil {
		t.Fatal(err)
	}
	want := three.Dump()

	vm := goja.New()
	fake, err := vm.RunString(fakeThree)
	if err != nil {
		t.Fatal(err)
	}
	fo := fake.ToObject(vm)
	if err := vm.Set("THREE", fo.Get("THREE")); err != nil {
		t.Fatal(err)
	}
	bundle, err := vm.RunString(b.JS)
	if err != nil {
		t.Fatal(err)
	}
	mk, _ := goja.AssertFunction(bundle)
	exports, err := mk(goja.Undefined(), fo.Get("host"))
	if err != nil {
		t.Fatal(err)
	}
	eo := exports.ToObject(vm)
	setup, _ := goja.AssertFunction(eo.Get("Setup"))
	frame, _ := goja.AssertFunction(eo.Get("Frame"))
	if _, err := setup(goja.Undefined(), vm.ToValue(16.0/9)); err != nil {
		t.Fatal(err)
	}
	if _, err := frame(goja.Undefined(), vm.ToValue(1.5)); err != nil {
		t.Fatal(err)
	}
	dumpFn, _ := goja.AssertFunction(fo.Get("dump"))
	d, err := dumpFn(goja.Undefined())
	if err != nil {
		t.Fatal(err)
	}

	var sb strings.Builder
	dumpFake(&sb, d.Export().([]any), 0)
	if got := sb.String(); got != want {
		t.Fatalf("the scenes differ\nnative:\n%s\nbindings:\n%s", want, got)
	}
}

// playSounds runs the program sounds and returns the results of its functions.
func playSounds(t *testing.T, in gostrict.Instance) string {
	t.Helper()
	var sb strings.Builder
	call := func(fn string, args []any, results ...any) {
		t.Helper()
		if err := gostrict.Call(context.Background(), in, fn, args, results...); err != nil {
			t.Fatal(err)
		}
	}
	call("Setup", []any{"/music.mp3", "/shot.wav"})
	call("Shoot", []any{4.0})
	for range 3 {
		var on bool
		call("Toggle", nil, &on)
		fmt.Fprintf(&sb, "playing %v\n", on)
	}
	call("Mute", nil)
	var n int32
	var sum float64
	call("Beat", nil, &n, &sum)
	fmt.Fprintf(&sb, "ranges %d sum %g\n", n, sum)
	return sb.String()
}

// TestThreeAudio runs a program with sound natively, in goja and in the vm: it is silent there, but its scene and the
// state of its sounds are the same.
func TestThreeAudio(t *testing.T) {
	b := compile(t, "internal/examples/sounds")
	run := func(e gostrict.Engine, host gostrict.Funcs) string {
		in, err := e.Load(context.Background(), b, host)
		if err != nil {
			t.Fatal(err)
		}
		return playSounds(t, in) + three.Dump()
	}
	want := run(nativeEngine("sounds"), nil)
	for name, e := range map[string]gostrict.Engine{"goja": goEngine, "vm": vmEngine} {
		if got := run(e, three.Host()); got != want {
			t.Fatalf("the sounds differ\nnative:\n%s\n%s:\n%s", want, name, got)
		}
	}
	for _, s := range []string{"playing false\nplaying true\nplaying false\nranges 0 sum 0\n", "    AudioListener pos=[0.00 0.00 0.00] rot=[0.00 0.00 0.00] scale=1.00 volume=0.00\n", "    PositionalAudio pos="} {
		if !strings.Contains(want, s) {
			t.Fatalf("%q is missing:\n%s", s, want)
		}
	}
}

// fakeSound adds the sound of the component in the browser, see web/vuejs/src/components/threejs/audio.ts, to fakeThree.
// It records the calls with the kind of the sound and is as strict as the real one about the names of the functions.
const fakeSound = `(function (fake) {
	const calls = [];
	const name = (v) => (v && v.kind ? v.kind : JSON.stringify(v));
	const obj = (kind) => { const o = new fake.THREE.Group(); o.kind = kind; return o; };
	const record = (fn, result) => (...args) => { calls.push(fn + '(' + args.map(name).join(' ') + ')'); return result ? result(...args) : undefined; };
	const on = new Set();
	const audio = {
		listener: record('listener', () => obj('AudioListener')),
		sound: record('sound', (l, positional) => obj(positional ? 'PositionalAudio' : 'Audio')),
		load: record('load', (url) => ({ kind: 'AudioBuffer ' + url })),
		analyser: record('analyser', () => ({ getAverageFrequency: () => 51, getFrequencyData: () => Uint8Array.from([1, 2, 3]) })),
		play: record('play', (s) => { on.add(s); }),
		pause: record('pause', (s) => { on.delete(s); }),
		stop: record('stop', (s) => { on.delete(s); }),
		isPlaying: (s) => on.has(s),
	};
	for (const fn of ['setBuffer', 'playOnce', 'setLoop', 'setVolume', 'setPlaybackRate', 'setMasterVolume', 'setRefDistance',
		'setRolloffFactor', 'setDistanceModel', 'setMaxDistance', 'setDirectionalCone']) audio[fn] = record(fn);
	fake.host.audio = audio;
	return () => calls.join('\n');
})`

// TestThreeAudioBindings runs the program with the bindings of lib/three in goja against a fake of the component and
// checks, which functions of the component the program calls.
func TestThreeAudioBindings(t *testing.T) {
	b := compile(t, "internal/examples/sounds")
	vm := goja.New()
	fake, err := vm.RunString(fakeThree)
	if err != nil {
		t.Fatal(err)
	}
	fo := fake.ToObject(vm)
	if err := vm.Set("THREE", fo.Get("THREE")); err != nil {
		t.Fatal(err)
	}
	sound, err := vm.RunString(fakeSound)
	if err != nil {
		t.Fatal(err)
	}
	mkSound, _ := goja.AssertFunction(sound)
	calls, err := mkSound(goja.Undefined(), fake)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := vm.RunString(b.JS)
	if err != nil {
		t.Fatal(err)
	}
	mk, _ := goja.AssertFunction(bundle)
	exports, err := mk(goja.Undefined(), fo.Get("host"))
	if err != nil {
		t.Fatal(err)
	}
	call := func(fn string, args ...any) goja.Value {
		t.Helper()
		f, _ := goja.AssertFunction(exports.ToObject(vm).Get(fn))
		var vals []goja.Value
		for _, a := range args {
			vals = append(vals, vm.ToValue(a))
		}
		v, err := f(goja.Undefined(), vals...)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	call("Setup", "/music.mp3", "/shot.wav")
	call("Shoot", 4.0)
	if call("Toggle").ToBoolean() || !call("Toggle").ToBoolean() {
		t.Fatal("the music does not toggle")
	}
	call("Mute")
	if got := fmt.Sprint(call("Beat").Export()); got != "[3 6]" {
		t.Fatalf("got the frequencies %s", got)
	}

	const want = `listener()
sound(AudioListener false)
sound(AudioListener true)
analyser(Audio 64)
load("/shot.wav")
setBuffer(PositionalAudio AudioBuffer /shot.wav)
setRefDistance(PositionalAudio 2)
setRolloffFactor(PositionalAudio 1.5)
setDistanceModel(PositionalAudio "linear")
setMaxDistance(PositionalAudio 50)
setDirectionalCone(PositionalAudio 90 180 0.25)
load("/music.mp3")
setBuffer(Audio AudioBuffer /music.mp3)
setLoop(Audio true)
setVolume(Audio 0.5)
play(Audio)
setPlaybackRate(PositionalAudio 1.25)
playOnce(PositionalAudio)
pause(Audio)
play(Audio)
stop(PositionalAudio)
setMasterVolume(AudioListener 0)`
	callsFn, _ := goja.AssertFunction(calls)
	got, err := callsFn(goja.Undefined())
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != want {
		t.Fatalf("got the calls\n%s\nwant\n%s", got, want)
	}
}

// TestThreeAudioHost checks, that the component in the browser has each function, which a binding calls.
func TestThreeAudioHost(t *testing.T) {
	header, err := os.ReadFile("lib/three/three.go")
	if err != nil {
		t.Fatal(err)
	}
	host, err := os.ReadFile("../../web/vuejs/src/components/threejs/audio.ts")
	if err != nil {
		t.Fatal(err)
	}
	fns := regexp.MustCompile(`\$host\.audio\.(\w+)\(`).FindAllStringSubmatch(string(header), -1)
	if len(fns) < 15 {
		t.Fatalf("premise: the header calls only %d functions", len(fns))
	}
	for _, m := range fns {
		if !regexp.MustCompile(`(?m)^\t` + m[1] + `\(`).Match(host) {
			t.Errorf("AudioHost has no function %s", m[1])
		}
	}
}

// dumpFake formats a node of the fake three.js like three.Dump.
func dumpFake(sb *strings.Builder, n []any, depth int) {
	num := func(v any) float64 {
		switch v := v.(type) {
		case int64:
			return float64(v)
		case float64:
			return v
		}
		return 0
	}
	vec := func(v any) [3]float64 {
		l := v.([]any)
		return [3]float64{num(l[0]), num(l[1]), num(l[2])}
	}
	fmt.Fprintf(sb, "%s%s pos=%.2f rot=%.2f scale=%.2f", strings.Repeat("  ", depth), n[0], vec(n[1]), vec(n[2]), num(n[3]))
	if c := num(n[4]); c >= 0 {
		fmt.Fprintf(sb, " color=%06x", uint32(c))
	}
	if name := n[5].(string); name != "" {
		fmt.Fprintf(sb, " name=%q", name)
	}
	if n[6].(bool) {
		sb.WriteString(" hidden")
	}
	sb.WriteByte('\n')
	for _, c := range n[7].([]any) {
		dumpFake(sb, c.([]any), depth+1)
	}
}
