// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package transcription

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"testing"

	"go.wdy.de/nago/application/ai/file"
)

func TestAudioFileName(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mimeType file.Type
		want     string
	}{
		{"", "audio/webm;codecs=opus", "audio.webm"},
		{"", "audio/mp4", "audio.m4a"},
		{"", "audio/ogg; codecs=opus", "audio.ogg"},
		{"diktat", "audio/wav", "diktat.wav"},
		{"memo.mp3", "audio/webm", "memo.mp3"},
		{"", "", "audio"},
		{"", "something/else", "audio"},
	} {
		if got := (Audio{Name: tc.name, MimeType: tc.mimeType}).FileName(); got != tc.want {
			t.Errorf("%q of type %q: got %q, want %q", tc.name, tc.mimeType, got, tc.want)
		}
	}

	if got := (Audio{MimeType: "audio/webm;codecs=opus"}).Type(); got != "audio/webm" {
		t.Errorf("the type must come without parameters, got %q", got)
	}
}

func TestAudioRead(t *testing.T) {
	if buf, err := (Audio{Open: Bytes([]byte("abc"))}).Read(); err != nil || string(buf) != "abc" {
		t.Fatalf("got %q %v", buf, err)
	}

	for _, a := range []Audio{{}, {Open: Bytes(nil)}} {
		if _, err := a.Read(); !errors.Is(err, ErrNoAudio) {
			t.Fatalf("expected ErrNoAudio, got %v", err)
		}
	}

	if buf, err := (Audio{Open: Bytes(make([]byte, MaxAudioSize))}).Read(); err != nil || len(buf) != MaxAudioSize {
		t.Fatalf("a recording of the maximum size must be read, got %d %v", len(buf), err)
	}

	if _, err := (Audio{Open: Bytes(make([]byte, MaxAudioSize+1))}).Read(); !errors.Is(err, ErrAudioTooLarge) {
		t.Fatalf("expected ErrAudioTooLarge, got %v", err)
	}

	broken := errors.New("broken")
	if _, err := (Audio{Open: func() (io.ReadCloser, error) { return nil, broken }}).Read(); !errors.Is(err, broken) {
		t.Fatalf("expected the cause, got %v", err)
	}

	closed := &closer{Reader: bytes.NewReader([]byte("abc"))}
	if _, err := (Audio{Open: func() (io.ReadCloser, error) { return closed, nil }}).Read(); err != nil || !closed.closed {
		t.Fatalf("the content must be closed, got %v", err)
	}
}

type closer struct {
	io.Reader
	closed bool
}

func (c *closer) Close() error {
	c.closed = true
	return nil
}

func TestLanguageCode(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "de-DE": "de", "de_AT": "de", "EN": "en", " fr ": "fr", "": "", "und": ""} {
		if got := (Options{Language: in}).LanguageCode(); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestTerms(t *testing.T) {
	got := Options{Keywords: []string{"Wokoda", " ", "Nago", "Wokoda", " Nago "}}.Terms()
	if !slices.Equal(got, []string{"Wokoda", "Nago"}) {
		t.Fatalf("got %q", got)
	}
}
