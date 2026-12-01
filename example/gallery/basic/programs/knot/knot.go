// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package knot is a program of the gostrict subset for the threejs demo of the gallery. It runs in the browser and
// rotates a torus knot.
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
