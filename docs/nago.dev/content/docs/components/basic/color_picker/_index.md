---
title: Color Picker
---

The color picker lets the user pick any color: in a color area with a hue bar and an alpha bar, or by typing it as
hex, HCT, RGB, HSV, HSL or CMYK. It lives in package `presentation/ui/colorpicker` and shows the picker inline. For a
compact field, which opens the picker in a dialog, use the [Color Picker Field](../../composite/color_picker_field/);
to offer a fixed set of colors, use the [Palette Picker](../../composite/palette_picker/).

![Color Picker](color_picker.webp)

```go
color := core.AutoState[Color](wnd).Init(func() Color { return "#1a73e8" })

colorpicker.Picker("Accent color", color.Get()).
	InputValue(color).
	SupportingText("Drag in the area or type a value").
	Frame(Frame{Width: L480})
```

The picker writes the picked color as lower case hex into the bound state: `#rrggbb` for an opaque color and
`#rrggbbaa` otherwise. With `DisableAlpha(true)`, the alpha bar is hidden and the state always gets an opaque color.
The area starts in the HSV color space; `Mode(colorpicker.ModeHCT)` starts it in HCT, the color space of the Nago
themes. The user switches between both in the picker.

## Constructors

| Constructor | Description |
|---|---|
| `func Picker(label string, value ui.Color) TPicker` | Picker creates a color picker showing the given value. |

## Methods

| Method | Description |
|---|---|
| `DisableAlpha(disable bool) TPicker` | DisableAlpha hides the alpha bar, so that only opaque colors can be picked. |
| `Disabled(disabled bool) TPicker` | Disables the user interaction. |
| `ErrorText(text string) TPicker` | Sets a validation message below the picker. |
| `Frame(frame ui.Frame) TPicker` | Sets the layout frame. |
| `FullWidth() TPicker` | Sets the width to the full available width. |
| `ID(id string) TPicker` | ID sets an optional identifier, which must be unique within the view tree. |
| `InputValue(state *core.State[ui.Color]) TPicker` | InputValue binds the state, into which the picked color is written. |
| `Mode(mode Mode) TPicker` | Mode selects the color space of the area and the hue bar. |
| `SupportingText(text string) TPicker` | Sets a hint below the picker. |
| `Visible(visible bool) TPicker` | Shows or hides the picker. |

## Related

- [Color Picker Field](../../composite/color_picker_field/), [Palette Picker](../../composite/palette_picker/)
- [Color](../../utility/color/)
- Tutorials: [Color picker](/docs/examples/tutorial-115-colorpicker/)
