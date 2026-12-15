// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nais_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/provider/nais"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/application/user"
)

func transcriptionModels(t *testing.T, speech transcription.Transcriptions) string {
	t.Helper()
	var res []string
	for m, err := range speech.Models(user.SU()) {
		if err != nil {
			t.Fatal(err)
		}

		res = append(res, string(m.ID)+"|"+m.Name)
	}

	return strings.Join(res, ",")
}

func TestTranscription(t *testing.T) {
	f, svc, _ := newWorld(t)
	speech := provider.TranscriptionsOf(nais.NewProvider(svc, nil)).Unwrap()

	if got := transcriptionModels(t, speech); got != "voxtral|Voxtral Mini,whisper|Whisper" {
		t.Fatalf("unexpected models %s", got)
	}

	opts := transcription.Options{
		Model:    "voxtral",
		Audio:    transcription.Audio{MimeType: "audio/webm;codecs=opus", Open: transcription.Bytes([]byte("sound"))},
		Language: "de-DE",
		Keywords: []string{"Nago", " ", "Wokoda", "Nago"},
		Context:  "Wie heißt du?",
	}

	res, err := speech.Transcribe(context.Background(), user.SU(), opts)
	if err != nil {
		t.Fatal(err)
	}

	want := transcription.Result{Text: "Moin zusammen", Language: "de", Model: "voxtral", Usage: transcription.Usage{Audio: 34 * time.Second, InputTokens: 432, OutputTokens: 5}}
	if res != want {
		t.Fatalf("unexpected result %+v", res)
	}

	form := url.Values{"model": {"voxtral"}, "language": {"de"}, "prompt": {"Wie heißt du?"}, "keywords[]": {"Nago", "Wokoda"}}
	if got := f.recordings[0]; got != "audio.webm|audio/webm|sound|[Nago Wokoda]|"+form.Encode() {
		t.Fatalf("unexpected form %s", got)
	}

	// the recording is sent again, after the token has been renewed
	f.mutex.Lock()
	f.access = "nai_expired_elsewhere"
	f.mutex.Unlock()
	if _, err := speech.Transcribe(context.Background(), user.SU(), opts); err != nil || len(f.recordings) != 2 || f.recordings[0] != f.recordings[1] {
		t.Fatalf("the recording must be sent again with a new token: %v %v", err, f.recordings)
	}
}

// A service, which does not know the transcription, ignores the kind and lists its chat models.
func TestServiceWithoutTranscription(t *testing.T) {
	f, svc, _ := newWorld(t)
	f.old = true
	if got := transcriptionModels(t, provider.TranscriptionsOf(nais.NewProvider(svc, nil)).Unwrap()); got != "" {
		t.Fatalf("a chat model must not be offered for speech, got %s", got)
	}
}

func TestTranscriptionErrors(t *testing.T) {
	f, svc, _ := newWorld(t)
	speech := provider.TranscriptionsOf(nais.NewProvider(svc, nil)).Unwrap()
	transcribe := func(audio string) error {
		_, err := speech.Transcribe(context.Background(), user.SU(), transcription.Options{Audio: transcription.Audio{Open: transcription.Bytes([]byte(audio))}})
		return err
	}

	// nothing is sent without a recording
	if err := transcribe(""); !errors.Is(err, transcription.ErrNoAudio) || len(f.keys) != 0 {
		t.Fatalf("expected ErrNoAudio and no call, got %v %v", err, f.keys)
	}

	for _, c := range []struct {
		status int
		code   string
		busy   bool
	}{
		{http.StatusNotFound, "model_not_allowed", false},
		{http.StatusTooManyRequests, "rate_limited", true},
		// waiting does not help, until the next day
		{http.StatusTooManyRequests, nais.CodeBudgetExhausted, false},
	} {
		f.refuse = func() (int, string) { return c.status, c.code }
		err := transcribe("sound")

		var e *nais.Error
		if !errors.As(err, &e) || e.Status != c.status || e.Code != c.code || errors.Is(err, provider.TooManyRequests) != c.busy {
			t.Fatalf("%s: unexpected error %v", c.code, err)
		}
	}
}
