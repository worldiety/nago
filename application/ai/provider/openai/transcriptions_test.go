// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/transcription"
)

// upload is a transcription request as the server got it.
type upload struct {
	fields   url.Values
	name     string
	mimeType string
	content  string
}

func transcriptionServer(t *testing.T, models string, status int, answer string) (*openaiProvider, *[]upload) {
	t.Helper()
	var uploads []upload
	_, p := newFakeServer(t, func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			writeJSON(w, 200, models)
		case "POST /v1/audio/transcriptions":
			f, header, err := r.FormFile("file")
			if err != nil {
				t.Errorf("no file: %v", err)
				return
			}

			buf, _ := io.ReadAll(f)
			uploads = append(uploads, upload{fields: url.Values(r.MultipartForm.Value), name: header.Filename, mimeType: header.Header.Get("Content-Type"), content: string(buf)})
			writeJSON(w, status, answer)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	p.now = func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	return p, &uploads
}

func recording() transcription.Options {
	return transcription.Options{
		Audio:    transcription.Audio{MimeType: "audio/webm;codecs=opus", Open: transcription.Bytes([]byte("sound"))},
		Language: "de-DE",
		Keywords: []string{"Nago", "Wokoda"},
		Context:  "Welche Anwendung?",
	}
}

const audioModels = `{"data":[{"id":"gpt-5.1"},{"id":"whisper-1"},{"id":"gpt-4o-transcribe"},{"id":"gpt-4o-transcribe-diarize"},{"id":"gpt-transcribe"},{"id":"gpt-realtime-whisper"},{"id":"gpt-4o-mini-tts"},{"id":"old-transcribe","shutdown_date":"2026-12-11"}]}`

func TestTranscriptionModels(t *testing.T) {
	p, _ := transcriptionServer(t, audioModels, 200, ``)

	var ids []model.ID
	for m, err := range provider.TranscriptionsOf(p).Unwrap().Models(nil) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}

	if !slices.Equal(ids, []model.ID{"gpt-transcribe", "gpt-4o-transcribe", "whisper-1"}) {
		t.Fatalf("the recommended model comes first, without those for something else, got %v", ids)
	}

	// none of them is offered for the chat
	for m, err := range p.completions.Models(nil) {
		if err != nil || m.ID != "gpt-5.1" {
			t.Fatalf("unexpected chat model %v %v", m.ID, err)
		}
	}
}

func TestTranscribe(t *testing.T) {
	p, uploads := transcriptionServer(t, audioModels, 200, `{"text":" Moin. ","languages":[{"code":"de"}],"usage":{"type":"tokens","input_tokens":14,"output_tokens":3,"total_tokens":17}}`)

	// without a model, the recommended one transcribes; it takes the keywords apart from the prompt
	res, err := provider.TranscriptionsOf(p).Unwrap().Transcribe(context.Background(), nil, recording())
	if err != nil {
		t.Fatal(err)
	}

	if res != (transcription.Result{Text: "Moin.", Language: "de", Model: "gpt-transcribe", Usage: transcription.Usage{InputTokens: 14, OutputTokens: 3}}) {
		t.Fatalf("unexpected result %+v", res)
	}

	got := (*uploads)[0]
	if got.name != "audio.webm" || got.mimeType != "audio/webm" || got.content != "sound" {
		t.Fatalf("unexpected file %+v", got)
	}

	want := url.Values{"model": {"gpt-transcribe"}, "response_format": {"json"}, "language": {"de"}, "keywords[]": {"Nago", "Wokoda"}, "prompt": {"Welche Anwendung?"}}
	if got.fields.Encode() != want.Encode() {
		t.Fatalf("unexpected fields %v", got.fields)
	}
}

// Any other model only knows the prompt, and a model like Whisper is billed by the duration.
func TestTranscribeWithWhisper(t *testing.T) {
	p, uploads := transcriptionServer(t, audioModels, 200, `{"text":"Moin","usage":{"type":"duration","seconds":2.5}}`)

	opts := recording()
	opts.Model = "whisper-1"
	res, err := provider.TranscriptionsOf(p).Unwrap().Transcribe(context.Background(), nil, opts)
	if err != nil || res.Usage != (transcription.Usage{Audio: 2500 * time.Millisecond}) {
		t.Fatalf("unexpected result %+v %v", res, err)
	}

	if f := (*uploads)[0].fields; f.Get("prompt") != "Welche Anwendung?\nNago, Wokoda" || f.Has("keywords[]") {
		t.Fatalf("unexpected fields %v", f)
	}
}

func TestTranscribeFails(t *testing.T) {
	ctx := context.Background()

	p, uploads := transcriptionServer(t, `{"data":[{"id":"gpt-5.1"}]}`, 200, `{}`)
	if _, err := provider.TranscriptionsOf(p).Unwrap().Transcribe(ctx, nil, recording()); !errors.Is(err, transcription.ErrNoModel) {
		t.Fatalf("expected ErrNoModel, got %v", err)
	}

	if _, err := provider.TranscriptionsOf(p).Unwrap().Transcribe(ctx, nil, transcription.Options{Model: "whisper-1"}); !errors.Is(err, transcription.ErrNoAudio) {
		t.Fatalf("expected ErrNoAudio, got %v", err)
	}

	if len(*uploads) != 0 {
		t.Fatal("nothing must have been sent")
	}

	p, _ = transcriptionServer(t, audioModels, 400, `{"error":{"message":"Invalid file format.","type":"invalid_request_error","param":"file","code":null}}`)
	var apiErr *APIError
	if _, err := provider.TranscriptionsOf(p).Unwrap().Transcribe(ctx, nil, recording()); !errors.As(err, &apiErr) || apiErr.Message != "Invalid file format." {
		t.Fatalf("expected the message of the api, got %v", err)
	}

	p, _ = transcriptionServer(t, audioModels, 429, `{"error":{"message":"Slow down","type":"requests","code":"rate_limit_exceeded"}}`)
	if _, err := provider.TranscriptionsOf(p).Unwrap().Transcribe(ctx, nil, recording()); !errors.Is(err, completion.TooManyRequests) {
		t.Fatalf("expected TooManyRequests, got %v", err)
	}
}

// Azure OpenAI names deployments, which do not tell, what they can.
func TestNoTranscriptionsWithFixedModels(t *testing.T) {
	p := NewProviderAt("azure", Settings{}, Endpoint{BaseURL: "https://example.com/openai/v1", Models: []model.Model{{ID: "my-gpt"}}})
	if provider.TranscriptionsOf(p).IsSome() {
		t.Fatal("nothing tells which deployment transcribes")
	}
}
