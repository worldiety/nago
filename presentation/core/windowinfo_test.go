// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"reflect"
	"testing"

	"go.wdy.de/nago/presentation/proto"
)

func TestNewWindowInfo(t *testing.T) {
	const ua = "Mozilla/5.0 (Linux; Android 16; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Mobile Safari/537.36"
	got := newWindowInfo(proto.WindowInfo{
		Width:             390,
		Height:            844,
		Density:           3,
		SizeClass:         proto.SizeClassMedium,
		ColorScheme:       proto.Dark,
		SystemColorScheme: proto.Light,
		UserAgent:         ua,
	})

	want := WindowInfo{
		Width:             390,
		Height:            844,
		Density:           3,
		SizeClass:         SizeClassMedium,
		ColorScheme:       Dark,
		SystemColorScheme: Light,
		UserAgent:         ua,
	}

	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// TestNewWindowInfoLosesNoField sets each field of the window info of the frontend, also one added later, and expects
// it in the window info of the scope.
func TestNewWindowInfoLosesNoField(t *testing.T) {
	var in proto.WindowInfo
	src := reflect.ValueOf(&in).Elem()
	for i := range src.NumField() {
		f := src.Field(i)
		switch {
		case f.Kind() == reflect.String:
			f.SetString("x")
		case f.CanFloat():
			f.SetFloat(1.5)
		case f.CanUint():
			f.SetUint(2)
		default:
			t.Fatalf("set the field %s of kind %s", src.Type().Field(i).Name, f.Kind())
		}
	}

	dst := reflect.ValueOf(newWindowInfo(in))
	if dst.NumField() != src.NumField() {
		t.Fatalf("the frontend sends %d fields, the scope keeps %d", src.NumField(), dst.NumField())
	}

	for i := range dst.NumField() {
		if dst.Field(i).IsZero() {
			t.Errorf("newWindowInfo loses %s", dst.Type().Field(i).Name)
		}
	}
}
