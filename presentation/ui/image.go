// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"bytes"
	"encoding/base64"

	"go.wdy.de/nago/application/image"
	httpimage "go.wdy.de/nago/application/image/http"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// ObjectFit declares how to layout an image in the according image view.
// If 0 or omitted, an automatic behavior is applied. This may treat SVG and raster formats differently.
type ObjectFit int

const (
	// FitAuto is mostly undefined and used to not break the default behavior of the web-renderer.
	// For raster images like png or jpg this results in FitCover and for SVG it is FitFill.
	FitAuto ObjectFit = 0
	// FitFill fills the entire image view by stretching the pixel buffer.
	FitFill ObjectFit = 1
	// FitCover fills the entire image view, possibly zooming the image so much, that the resolution would
	// not be enough for a sharp image or to understand the image geometrics at all.
	FitCover ObjectFit = 2
	// FitContain is the inverse of FitCover which means still respecting the aspect ratio but scaling the
	// image down so that it can be seen entirely and the image view adds transparent borders (letterboxing).
	FitContain ObjectFit = 3
	// FitNone maps the pixel buffer 1:1 into its render context.
	FitNone ObjectFit = 4
	// FitRepeat repeats the image in both directions to fill the entire image view with a 1:1 mapping of the
	// pixel buffer.
	FitRepeat ObjectFit = 5
)

// TImage is a basic component (Image).
// It displays raster or vector images with support for light/dark mode variants,
// SVG embedding, object fit, custom colors, borders, padding, and accessibility.
// The component can also be toggled invisible when needed.
type TImage struct {
	lightUri, darkUri  proto.URI     // URIs for light and dark mode images
	accessibilityLabel string        // label for accessibility (e.g., screen readers)
	invisible          bool          // when true, the image is not rendered
	border             proto.Border  // border styling around the image
	frame              Frame         // layout frame for size and positioning
	padding            proto.Padding // inner spacing around the image
	svg                proto.SVG     // embedded SVG content
	fillColor          Color         // fill color for SVGs
	strokeColor        Color         // stroke color for SVGs
	objectFit          ObjectFit     // how the image should scale within its frame
	light, dark        []byte        // optional inline binary image data for light/dark mode
	onLoadError        func()        // called, if the client cannot show the image of the uri
}

// Image creates a new image with a default frame size of Auto x L160.
func Image() TImage {
	return TImage{
		frame: Frame{}.Size(Auto, L160),
	}
}

// ImageIcon renders default with L24/L24 size and is invisible if svg is empty.
func ImageIcon(svg core.SVG) TImage {
	if svg.Empty() {
		return TImage{invisible: true}
	}

	return Image().Embed(svg).Frame(Frame{}.Size(L24, L24)).(TImage)
}

// ImageIconAdaptive renders default with L24/L24 size and is invisible if svg is empty.
func ImageIconAdaptive(onLight, onDark core.SVG) TImage {
	if onLight.Empty() {
		return TImage{invisible: true}
	}

	return Image().EmbedAdaptive(onLight, onDark).Frame(Frame{}.Size(L24, L24)).(TImage)
}

// URI can be used for static image resources which are not provided by
// the ui component itself. The source may be a hand written REST endpoint
// or even any third-party resource from a different domain.
// If you need optimized data access and caching policies, you have to use this
// way.
// See also [core.Window.AsURI] for an uncached dynamically delivered image resource.
func (c TImage) URI(uri core.URI) TImage {
	c.lightUri = proto.URI(uri)
	return c
}

// URIAdaptive is like [TImage.Embed] but picks whatever fits best.
func (c TImage) URIAdaptive(light, dark core.URI) TImage {
	c.lightUri = proto.URI(light)
	c.darkUri = proto.URI(dark)
	return c
}

// Adaptive sets the image to use different sources for light and dark themes.
// It generates URIs for both light and dark variants with fixed dimensions (512x512)
// and no fitting, then applies them to the image.
func (c TImage) Adaptive(light, dark image.ID) TImage {
	return c.URIAdaptive(
		httpimage.URI(light, image.FitNone, 512, 512),
		httpimage.URI(dark, image.FitNone, 512, 512),
	)
}

// FillColor set the internal fill color value and is only applicable for embedded SVG images, which use fill=currentColor.
// Otherwise, a broken or no effect will be seen.
func (c TImage) FillColor(color Color) TImage {
	c.fillColor = color
	return c
}

// StrokeColor set the internal stroke color value and is only applicable for embedded SVG images, which use fill=strokeColor.
// Otherwise, a broken or no effect will be seen.
func (c TImage) StrokeColor(color Color) TImage {
	c.strokeColor = color
	return c
}

// Embed encodes the given buffer within the components attributes. This may be fine to
// load small images synchronously, but it may break the channel, the server or the frontend, if too large.
// Better use [application.Resource] for large static images. Embedding image data in the range of 100-200 byte
// is totally fine, though. The resource URI alone is already about 100 characters long.
// Usually, embedding SVGs in the range of 1-2KiB is also fine. To optimize render performance,
// the system uses a special caching technique. Important: due to caching, do not submit ever-changing SVGs, because
// the backend and the frontend may suffer from cache overflow. This will half the typical required bandwidth
// for icon heavy use cases. The larger the SVG, the better the effect.
// An embedded SVG becomes part of the page. The web frontend removes everything active from it, like scripts,
// event handlers, foreignObject and javascript: URLs, before it is inserted. Shapes, styles and currentColor
// are kept.
// See also [TImage.EmbedAdaptive].
func (c TImage) Embed(buf []byte) TImage {
	c.light = buf
	return c
}

// EmbedAdaptive is like [TImage.Embed] but picks whatever fits best.
func (c TImage) EmbedAdaptive(light, dark []byte) TImage {
	c.light = light
	c.dark = dark
	return c
}

// AccessibilityLabel sets a label for screen readers. See also https://www.w3.org/WAI/tutorials/images/decision-tree/.
func (c TImage) AccessibilityLabel(label string) DecoredView {
	c.accessibilityLabel = label
	return c
}

// Visible controls the visibility of the image; setting false hides it.
func (c TImage) Visible(b bool) DecoredView {
	c.invisible = b
	return c
}

// Padding sets the inner spacing around the image.
func (c TImage) Padding(padding Padding) DecoredView {
	c.padding = padding.ora()
	return c
}

// Border sets the border styling of the image.
func (c TImage) Border(border Border) DecoredView {
	c.border = border.ora()
	return c
}

// Frame sets the layout frame of the image, including size and positioning.
func (c TImage) Frame(frame Frame) DecoredView {
	c.frame = frame
	return c
}

// WithFrame applies a transformation function to the image's frame
// and returns the updated component.
func (c TImage) WithFrame(fn func(Frame) Frame) DecoredView {
	c.frame = fn(c.frame)
	return c
}

// ObjectFit sets how the image should be resized or scaled inside its frame
// (e.g., contain, cover, or none).
func (c TImage) ObjectFit(fit ObjectFit) TImage {
	c.objectFit = fit
	return c
}

// OnLoadError sets a callback, which is called, if the client cannot load or decode the image of the URI, e.g. a format
// which only some browsers know. Use it to show something else instead of a broken image. An embedded SVG never calls it.
func (c TImage) OnLoadError(fn func()) TImage {
	c.onLoadError = fn
	return c
}

// Render builds and returns the protocol representation of the image.
func (c TImage) Render(ctx core.RenderContext) core.RenderNode {
	// start of delayed encoding
	if c.light != nil || c.dark != nil {
		var buf []byte
		if ctx.Window().Info().PrefersDark() {
			buf = c.dark
		} else {
			buf = c.light
		}

		if buf == nil {
			if c.light != nil {
				buf = c.light
			} else {
				buf = c.dark
			}
		}

		isSvg := bytes.Contains(buf[:min(len(buf), 512)], []byte("<svg"))
		if isSvg {
			c.svg = buf
			c.lightUri = ""
		} else {
			b64 := base64.StdEncoding.EncodeToString(buf)
			c.lightUri = proto.URI(`data:application/octet-stream;base64,` + b64)
		}

	}
	// end of delayed encoding

	svgData := c.svg

	myUri := c.lightUri
	if c.lightUri != "" && c.darkUri != "" {
		if ctx.Window().Info().PrefersDark() {
			myUri = c.darkUri
		} else {
			myUri = c.lightUri
		}
	}

	if myUri == "" && len(svgData) == 0 {
		// browsers may cause awkward renderings of empty images
		return &proto.Stack{
			Orientation:        proto.Vertical,
			AccessibilityLabel: proto.Str(c.accessibilityLabel),
			Invisible:          proto.Bool(c.invisible),
			Border:             proto.BorderStates{Initial: c.border},
			Frame:              c.frame.ora(),
			Padding:            c.padding,
		}
	}

	return &proto.Img{
		Uri:                myUri,
		AccessibilityLabel: proto.Str(c.accessibilityLabel),
		Invisible:          proto.Bool(c.invisible),
		Border:             c.border,
		Frame:              c.frame.ora(),
		Padding:            c.padding,
		SVG:                svgData,
		FillColor:          proto.Color(c.fillColor),
		StrokeColor:        proto.Color(c.strokeColor),
		ObjectFit:          proto.ObjectFit(c.objectFit),
		OnLoadError:        ctx.MountCallback(c.onLoadError),
	}
}
