---
title: Background
---

A `Background` paints a stack of layers behind the content of a [VStack](../../layout/vstack/) or
[HStack](../../layout/hstack/): linear gradients and images. Each appended layer is drawn on top of the previous
ones, so add the image first and a gradient for readability afterwards. For a plain color use `BackgroundColor`
instead.

![Background](background.webp)

```go
return HStack(
	VStack(Text("AppendLinearGradient").Color(ColorWhite)).
		Background(Background{}.AppendLinearGradient("#1940BF", "#FA2C7F")).
		Frame(Frame{}.Size(L320, L160)).
		Border(Border{}.Radius(L16)),
	VStack(Text("two layers").Color(ColorWhite)).
		Background(Background{}.
			AppendLinearGradient("#01BA6C", "#1CCDFB").
			AppendLinearGradient("#00000000", "#000000AA"),
		).
		Frame(Frame{}.Size(L320, L160)).
		Border(Border{}.Radius(L16)),
).Gap(L16).BackgroundColor(ColorCardBody).Padding(Padding{}.All(L16))
```

The gradients run from top to bottom. Theme [colors](../color/) like `M5` can be used as gradient colors as well.

## Blur what is behind a view

`BackdropBlur` blurs everything behind the view, so that a bar or a button which floats above a page stays readable.
The blur is only visible where the view is transparent, so combine it at most with a translucent color.

```go
HStack(TertiaryButton(closeAll).Title("Close all")).
	Background(Background{}.BackdropBlur(L8)).
	BackgroundColor(M1.WithTransparency(40)).
	Border(Border{}.Radius(L20))
```

{{< callout type="warning" >}}
Never blur a view which is repeated, e.g. within a list or the rows of a table. Each blurred view costs the browser a
compositing layer of its own, and as soon as the memory of the GPU runs short, Chrome leaves out parts of the page:
dialogs are cut off and rows are missing after scrolling. Whether it happens depends on the device. If it is just about
readable text, a translucent background color is often enough and costs nothing.
{{< /callout >}}

## Methods

| Method | Description |
|--------|-------------|
| `AppendLinearGradient(colors ...Color) Background` | Appends a gradient equally distributed between all given colors on top of the prior layers. |
| `AppendURI(uri core.URI) Background` | Appends the image at the given URI on top of the prior layers. |
| `BackdropBlur(radius Length) Background` | Blurs everything behind the view. Expensive, never use it for repeated views. |
| `Fit(fit ObjectFit) Background` | Sets how images are fitted, e.g. `FitCover` or `FitContain`. |

## Related

- [Color](../color/), [Stack](../../layout/stack/)
- Tutorials: [Background](/docs/examples/tutorial-83-background/)
