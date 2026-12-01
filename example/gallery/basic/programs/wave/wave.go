// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package wave is a program of the gostrict subset for the canvas2 demo of the gallery. It runs in the browser and
// draws a wave of dots.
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
