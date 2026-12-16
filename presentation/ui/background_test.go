// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ui

import (
	"reflect"
	"testing"

	"go.wdy.de/nago/presentation/proto"
)

// A background may be a variable of a package, so each rendering and each view, which uses it, must get the same.
func TestBackground_IsAValue(t *testing.T) {
	shared := Background{}.AppendURI("a").AppendURI("b").AppendURI("c")
	want := proto.Strings{"url(c)", "url(b)", "url(a)"} // CSS has the topmost layer first

	for i := range 3 {
		if got := shared.proto().Image; !reflect.DeepEqual(got, want) {
			t.Fatalf("rendering %d has the layers %v, want %v", i, got, want)
		}
	}

	x, y := shared.AppendURI("x"), shared.AppendURI("y")
	if gotX, gotY := x.proto().Image[0], y.proto().Image[0]; gotX != "url(x)" || gotY != "url(y)" {
		t.Fatalf("two backgrounds of the same one share their layers: got %v and %v", gotX, gotY)
	}

	if got := shared.proto().Image; !reflect.DeepEqual(got, want) {
		t.Fatalf("extending a background has changed it: got %v, want %v", got, want)
	}
}

func TestBackground_BackdropBlur(t *testing.T) {
	plain := Background{}.AppendURI("a")
	blurred := plain.BackdropBlur(L8)

	if got := blurred.proto(); got.BackdropBlur != proto.Length(L8) || len(got.Image) != 1 {
		t.Fatalf("want the blur and the image, got %+v", got)
	}

	if got := plain.proto().BackdropBlur; got != "" {
		t.Fatalf("the original background must not blur, got %v", got)
	}

	removed := blurred.BackdropBlur("")
	if got := removed.proto().BackdropBlur; got != "" {
		t.Fatalf("an empty length must remove the blur, got %v", got)
	}
}
