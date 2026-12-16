// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"slices"
	"strings"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// Background paints images and gradients behind the content of a view and may blur what is behind the view itself. It is
// a value: each method returns a changed copy, so a Background can be kept, shared and extended.
type Background struct {
	fit          ObjectFit
	effectStack  []proto.Str
	backdropBlur Length
}

func (b Background) Fit(fit ObjectFit) Background {
	b.fit = fit
	return b
}

// AppendURI appends the given uri on the background effect stack. Beware of the effect order,
// which is defined as each append comes on top of the prior
// layer. This is the inverse order of CSS but technically more logical.
func (b Background) AppendURI(uri core.URI) Background {
	b.effectStack = append(slices.Clip(b.effectStack), "url("+proto.Str(uri)+")")
	return b
}

// AppendLinearGradient appends the defined gradient equally distributed between all given colors on the background
// effect stack. Beware of the effect order, which is defined as each append comes on top of the prior
// layer. This is the inverse order of CSS but technically more logical.
func (b Background) AppendLinearGradient(colors ...Color) Background {
	var tmp strings.Builder
	for i, color := range colors {
		if color.IsAbsolute() {
			tmp.WriteString(string(color))
		} else {
			tmp.WriteString("var(--")
			tmp.WriteString(string(color))
			tmp.WriteString(")")
		}

		if i < len(colors)-1 {
			tmp.WriteString(", ")
		}
	}

	b.effectStack = append(slices.Clip(b.effectStack), proto.Str("linear-gradient("+tmp.String()+")"))
	return b
}

// BackdropBlur blurs everything behind the view by the given radius, which makes the content of a view readable, if it
// floats above other content, like a bar or a button above a page. L8 is a good start, relative lengths in percent are
// not supported. The blur is only visible, where the view is transparent. Thus, combine it at most with a translucent
// color, see [Color.WithTransparency]. An empty length removes the blur.
//
// Never use it for a view, which is repeated, e.g. within a list or the rows of a table. Each blurred view needs a
// compositing layer of its own in the browser, and within a container with rounded corners even several ones in the size
// of the entire container. As soon as the memory of the GPU runs short, Chrome leaves out parts of the page: dialogs are
// cut off and rows are missing after scrolling. This depends on the device, so you may not notice it on your own.
//
// If it is just about a readable text, a translucent background color is often enough and costs nothing.
func (b Background) BackdropBlur(radius Length) Background {
	b.backdropBlur = radius
	return b
}

func (b *Background) proto() *proto.Background {
	if b == nil {
		return nil
	}

	bg := &proto.Background{}

	switch b.fit {
	case FitFill:
		bg.Size = "100% 100%"
	case FitContain:
		bg.Size = "contain"
		bg.PositionX = 50
		bg.PositionY = 50
		bg.Repeat = "no-repeat"
	case FitCover:
		bg.Size = "cover"
		bg.PositionX = 50
		bg.PositionY = 50
	case FitNone:
		bg.Size = "contain"
		bg.Repeat = "repeat"
	case FitRepeat:
		bg.Size = "auto"
		bg.Repeat = "repeat"
	}

	// CSS has the topmost layer first. Reverse a copy, because the same background may be rendered many times.
	bg.Image = slices.Clone(b.effectStack)
	slices.Reverse(bg.Image)

	bg.BackdropBlur = b.backdropBlur.ora()

	return bg
}
