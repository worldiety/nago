---
title: Canvas2
---

Canvas2 is a 2D canvas, on which a program draws in the browser, e.g. a game or an editor which must react to the
pointer within the same frame. The program is written in the strict subset of Go of package
[`pkg/gostrict`](https://github.com/worldiety/nago/tree/main/pkg/gostrict), which your application translates to
JavaScript with package `presentation/ui/program`. It is valid Go as well, so you test it with `go test`. Unlike the
[Canvas](../../utility/canvas/), which streams each drawing command from the server, the program draws each frame
itself. The component lives in package `presentation/ui/canvas2`, the program draws with package
`pkg/gostrict/lib/canvas`.

![Canvas2](canvas2.webp)

The application embeds the sources of the program and translates them once:

```go
//go:embed programs/wave
var waveSources embed.FS

// the bundle is translated once, when the demo is shown first
var waveBundle = sync.OnceValue(func() *gostrict.Bundle {
	return program.MustCompileFS(waveSources, "programs/wave")
})

func view(wnd core.Window) core.View {
	return canvas2.Canvas("wave", waveBundle()).
		Init("Init", uint32(0x1a73e8ff)).
		Animate("Frame").
		Resize("Resize").
		Frame(Frame{Width: L560, Height: L200})
}
```

The program in `programs/wave` gets the context of its canvas with `canvas.Get` and draws a wave of dots in each
frame:

```go
package wave

import (
	"math"

	"go.wdy.de/nago/pkg/gostrict/lib/canvas"
)

const dots int32 = 24

var ctx = canvas.Get()

// State is the state of the drawing, which the component holds.
type State struct {
	Color         uint32
	Width, Height float64
}

// Init returns the state with the color of the dots as 0xRRGGBBAA.
func Init(color uint32) *State {
	return &State{Color: color}
}

// Resize takes the size of the component in CSS pixels.
func Resize(s *State, w, h float64) {
	s.Width, s.Height = w, h
}

// Frame draws the wave at the time t in seconds.
func Frame(s *State, t float64) {
	canvas.FillColor(ctx, 0xe8f0feff)
	canvas.FillRect(ctx, 0, 0, s.Width, s.Height)
	canvas.FillColor(ctx, s.Color)
	for i := range dots {
		x := (float64(i) + 0.5) * s.Width / float64(dots)
		y := s.Height/2 + math.Sin(t*2+float64(i)*0.5)*s.Height/3
		canvas.BeginPath(ctx)
		canvas.Arc(ctx, x, y, 6, 0, 2*math.Pi, false)
		canvas.Fill(ctx)
	}
}
```

The program draws in CSS pixels; the component scales the canvas to the pixels of the device. It neither clears the
canvas nor resets the fill style or the font between frames, so a frame usually starts with `canvas.Clear` or draws
its whole area. Colors are `uint32` values `0xRRGGBBAA`. The subset has no `int`, so the example counts with an
`int32`.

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
`gostrict.Router`. The tutorials show a game and a photo book editor, which use both directions.

Always give the component a size, e.g. a fixed height, because the program draws into the area which the component
gets.

## Constructors

| Constructor | Description |
|---|---|
| `func Canvas(id string, b *gostrict.Bundle) TCanvas` | Canvas creates a component, which runs the program of the bundle, e.g. one of `program.MustCompile`. The id must be unique within the window. |

## Methods

| Method | Description |
|---|---|
| `Animate(name string) TCanvas` | Animate sets the exported function, which the component calls in each animation frame with the time in seconds, e.g. `func Frame(s *State, t float64)`. |
| `Frame(frame ui.Frame) TCanvas` | Frame sets the layout of the component. |
| `Init(name string, args ...any) TCanvas` | Init sets the exported function, which the component calls first, and its arguments as neutral values, see `gostrict.ValueKind`. |
| `Inputs(types ...core.InputEventType) TCanvas` | Inputs sets the input events, which the component passes to the handler of `input.Event` of the program, see package `go.wdy.de/nago/pkg/gostrict/lib/input`. |
| `OnMessage(fn func(ctx context.Context, e gostrict.Envelope) error) TCanvas` | OnMessage sets the function, which handles the messages of the program, usually the Dispatch of a `gostrict.Router` with the typed functions of the backend. |
| `Resize(name string) TCanvas` | Resize sets the exported function, which the component calls with the aspect ratio, with the width and the height or with the width, the height and the device pixel ratio of its area in CSS pixels, before the first frame and whenever the size changes. |
| `Visible(visible bool) TCanvas` | Visible hides the component, if false. |

## Related

- [ThreeJS](../threejs/) for 3D scenes with a program, [Canvas](../../utility/canvas/) for 2D drawings from the
  server
- Tutorials: [Platformer](/docs/examples/tutorial-118-canvas2-platformer/),
  [Photo book](/docs/examples/tutorial-119-canvas2-photobook/)
