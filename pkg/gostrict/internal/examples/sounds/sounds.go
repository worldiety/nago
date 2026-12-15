// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package sounds plays music and the shots of a ship in three.js.
package sounds

import "go.wdy.de/nago/pkg/gostrict/lib/three"

var scene = three.NewScene()
var camera = three.NewCamera(60, 1, 0.1, 100)
var ship = three.NewMesh(three.NewBox(1, 1, 1), three.NewMaterial(0x4f8cff, 0.6, 0.25))
var listener = three.NewAudioListener()
var music = three.NewAudio(listener)
var shot = three.NewPositionalAudio(listener)
var spectrum = three.NewAudioAnalyser(music, 64)

// Setup shows the scene and starts the music.
func Setup(musicURL, shotURL string) {
	three.Add(camera, listener)
	three.Add(scene, camera)
	three.Add(ship, shot)
	three.Add(scene, ship)
	three.Show(scene, camera)

	three.SetBuffer(shot, three.LoadAudio(shotURL))
	three.SetRefDistance(shot, 2)
	three.SetRolloffFactor(shot, 1.5)
	three.SetDistanceModel(shot, "linear")
	three.SetMaxDistance(shot, 50)
	three.SetDirectionalCone(shot, 90, 180, 0.25)

	three.SetBuffer(music, three.LoadAudio(musicURL))
	three.SetLoop(music, true)
	three.SetVolume(music, 0.5)
	three.Play(music)
}

// Shoot plays the shot at the position of the ship.
func Shoot(x float64) {
	three.SetPosition(ship, x, 0, 0)
	three.SetPlaybackRate(shot, 1.25)
	three.PlayOnce(shot)
}

// Toggle pauses the music or continues it and tells, whether it plays.
func Toggle() bool {
	if three.IsPlaying(music) {
		three.Pause(music)
	} else {
		three.Play(music)
	}
	return three.IsPlaying(music)
}

// Mute ends the shots and mutes the rest.
func Mute() {
	three.Stop(shot)
	three.SetMasterVolume(listener, 0)
}

// Beat scales the ship with the music and returns the number of measured ranges and their sum.
func Beat() (int32, float64) {
	three.SetScale(ship, 1+three.AverageFrequency(spectrum)/255)
	sum := 0.0
	l := three.FrequencyData(spectrum)
	for v := range l.Values() {
		sum += v
	}
	return l.Len(), sum
}
