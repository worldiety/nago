---
title: Color Picker Field
---

The color picker field shows the current color with a label, like a text field. A click opens a dialog with a
[Color Picker](../../basic/color_picker/), and the picked color is written into the bound state when the user applies
it; cancel leaves the state unchanged. Use it in forms, where the inline picker takes too much room. Without a bound
state, the field is read-only. It lives in package `presentation/ui/colorpicker`.

![Color Picker Field](color_picker_field.webp)

```go
color := core.AutoState[Color](wnd).Init(func() Color { return "#6750a4" })

colorpicker.PickerField("Accent color", color.Get()).
	InputValue(color).
	SupportingText("A click opens the color picker").
	Frame(Frame{Width: L320})
```

Like the picker, the field writes `#rrggbb` for an opaque color and `#rrggbbaa` otherwise. `Mode` and `DisableAlpha`
are passed to the picker in the dialog.

## Constructors

| Constructor | Description |
|---|---|
| `func PickerField(label string, value ui.Color) TPickerField` | PickerField creates a field showing the given value. |

## Methods

| Method | Description |
|---|---|
| `DisableAlpha(disable bool) TPickerField` | DisableAlpha hides the alpha bar of the picker, so that only opaque colors can be picked. |
| `Disabled(disabled bool) TPickerField` | Disables the user interaction. |
| `ErrorText(text string) TPickerField` | Sets a validation message below the field. |
| `Frame(frame ui.Frame) TPickerField` | Sets the layout frame. |
| `FullWidth() TPickerField` | Sets the width to the full available width. |
| `InputValue(state *core.State[ui.Color]) TPickerField` | InputValue binds the state, into which the picked color is written. |
| `Mode(mode Mode) TPickerField` | Mode selects the color space of the picker. |
| `SupportingText(text string) TPickerField` | Sets a hint below the field. |
| `Visible(visible bool) TPickerField` | Shows or hides the field. |

## Related

- [Color Picker](../../basic/color_picker/), [Palette Picker](../palette_picker/)
- Tutorials: [Color picker](/docs/examples/tutorial-115-colorpicker/)
