---
title: ThreeJS
---

The ThreeJS component shows a 3D scene with [three.js](https://threejs.org/), which a program builds and animates in
the browser. The program is written in the strict subset of Go of package
[`pkg/gostrict`](https://github.com/worldiety/nago/tree/main/pkg/gostrict), which your application translates to
JavaScript with package `presentation/ui/program`. It is valid Go as well, so you test it with `go test`. It runs in
the frontend, so an animation runs at the frame rate of the browser without a round trip to the server. Use it for
3D views like product viewers or visualizations. The component lives in package `presentation/ui/threejs`, the
program uses package `pkg/gostrict/lib/three`.

![ThreeJS](threejs.webp)

The application embeds the sources of the program and translates them once:

```go
//go:embed programs/knot
var knotSources embed.FS

// the bundle is translated once, when the demo is shown first
var knotBundle = sync.OnceValue(func() *gostrict.Bundle {
	return program.MustCompileFS(knotSources, "programs/knot")
})

func view(wnd core.Window) core.View {
	return threejs.ThreeJS("knot", knotBundle()).
		Init("Init", 1.0).
		Animate("Frame").
		Resize("Resize").
		Antialias(true).
		Frame(Frame{Width: L560, Height: L320})
}
```

The program in `programs/knot` builds the scene in `Init`, hands it to the component with `three.Show` and moves it
in `Frame`:

```go
package knot

import "go.wdy.de/nago/pkg/gostrict/lib/three"

// State is the state of the scene, which the component holds.
type State struct {
	Speed float64
}

var scene = three.NewScene()
var camera = three.NewCamera(50, 1, 0.1, 100)
var knot = three.NewMesh(three.NewTorusKnot(1, 0.3), three.NewMaterial(0x4f8cff, 0.6, 0.25))

// Init builds the scene and shows it.
func Init(speed float64) *State {
	three.SetBackground(scene, 0x101418)
	three.SetPosition(camera, 0, 0, 6)
	three.Add(scene, knot)

	light := three.NewDirectionalLight(0xffffff, 2.5)
	three.SetPosition(light, 3, 5, 4)
	three.Add(scene, light)
	three.Add(scene, three.NewAmbientLight(0x8090a0, 0.8))

	three.Show(scene, camera)
	return &State{Speed: speed}
}

// Resize adapts the camera to the aspect ratio of the component.
func Resize(s *State, aspect float64) {
	three.SetAspect(camera, aspect)
}

// Frame rotates the knot to the time t in seconds.
func Frame(s *State, t float64) {
	a := t * s.Speed
	three.SetRotation(knot, a*0.4, a*0.7, 0)
}
```

The component calls the exported functions you name: `Init` first, with the arguments of the component. If it
returns a state, the component passes the state to the other functions. `Resize` gets the aspect ratio, the width
and the height, or the width, the height and the device pixel ratio of its area in CSS pixels, before the first frame
and whenever the size changes. `Animate` names the function, which the component calls in each animation frame with
the time in seconds. A render with other arguments or another id starts the program from the beginning.

Input events and messages of the backend go to handlers of the program, which are found by their signature: an
exported function, which takes the state and an `input.Event` of package `pkg/gostrict/lib/input`, receives the
pointer, wheel and key events, see `Inputs`. An exported function, which takes the state and a record of your own
message package, receives the messages, which the backend sends with `program.ChannelOf(wnd, id).Send`. A function
of the program returns messages to the backend as `msg.Out`, which `OnMessage` receives, usually with a
`gostrict.Router`. The [three.js tutorial](/docs/examples/tutorial-117-threejs/) shows both directions.

## Sound

A program plays sounds with the audio objects of three.js: an `AudioListener` hears the scene, an `Audio` is equally
loud everywhere, e.g. music, and a `PositionalAudio` gets quieter with its distance from the listener.

```go
var listener = three.NewAudioListener()
var music = three.NewAudio(listener)
var shot = three.NewPositionalAudio(listener)

func Init(musicURL, shotURL string) *State {
	three.Add(camera, listener)
	three.Add(ship, shot)
	three.SetBuffer(shot, three.LoadAudio(shotURL))
	three.SetBuffer(music, three.LoadAudio(musicURL))
	three.SetLoop(music, true)
	three.SetVolume(music, 0.4)
	three.Play(music)
	// ...
}

func OnInput(s *State, e input.Event) {
	if e.Type == input.PointerDown {
		three.PlayOnce(shot)
	}
}
```

- `Play` is for music and everything which goes on. `PlayOnce` is for effects, which may overlap, e.g. shots in quick
  succession.
- A browser allows no sound before the user has clicked or pressed a key on the page. `Play` waits for that and until
  the sound is loaded, while `PlayOnce` does nothing until then. The click which releases the sound is heard already.
- `LoadAudio` loads only URLs of your application, with up to 16 MiB per file, and reports the result as `asset.Loaded`
  or `asset.Failed` like `LoadTexture`. Use MP3 or WAV, which every browser plays.
- The sounds pause while the page is hidden and end with the component.
- `NewAudioAnalyser` measures the frequencies of a sound, e.g. to move the scene with the music.

## Size

Always give the component a size, e.g. a fixed height, because the program draws into the area which the component
gets.

## Constructors

| Constructor | Description |
|---|---|
| `func ThreeJS(id string, b *gostrict.Bundle) TThreeJS` | ThreeJS creates a component, which runs the program of the bundle, e.g. one of `program.MustCompile`. The id must be unique within the window. |

## Methods

| Method | Description |
|---|---|
| `Animate(name string) TThreeJS` | Animate sets the exported function, which the component calls in each animation frame with the time in seconds, e.g. `func Frame(s *State, t float64)`. |
| `Antialias(antialias bool) TThreeJS` | Antialias smooths the edges of the scene at some cost of performance. |
| `Frame(frame ui.Frame) TThreeJS` | Frame sets the layout of the component. |
| `Init(name string, args ...any) TThreeJS` | Init sets the exported function, which the component calls first, and its arguments as neutral values, see `gostrict.ValueKind`. |
| `Inputs(types ...core.InputEventType) TThreeJS` | Inputs sets the input events, which the component passes to the handler of `input.Event` of the program, see package `go.wdy.de/nago/pkg/gostrict/lib/input`. |
| `OnMessage(fn func(ctx context.Context, e gostrict.Envelope) error) TThreeJS` | OnMessage sets the function, which handles the messages of the program, usually the Dispatch of a `gostrict.Router` with the typed functions of the backend. |
| `Resize(name string) TThreeJS` | Resize sets the exported function, which the component calls with the aspect ratio, with the width and the height or with the width, the height and the device pixel ratio of its area in CSS pixels, before the first frame and whenever the size changes. |
| `Visible(visible bool) TThreeJS` | Visible hides the component, if false. |

## Related

- [Canvas2](../canvas2/) for 2D drawings with a program, [Canvas](../../utility/canvas/) for 2D drawings from the
  server
- Tutorials: [three.js](/docs/examples/tutorial-117-threejs/)
