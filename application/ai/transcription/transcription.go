// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package transcription turns speech into text.
//
// It is a capability of its own next to the completions: a recording goes in, its text comes out, and the models,
// which do so, are no chat models. A provider offers it as an option, see provider.TranscriptionsOf.
package transcription

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
)

// MaxAudioSize is the largest recording, which every provider takes. OpenAI refuses a larger file; compressed speech
// of this size lasts for hours.
const MaxAudioSize = 25 * 1024 * 1024

var (
	// ErrNoAudio is returned for a recording without content.
	ErrNoAudio = errors.New("the recording is empty")
	// ErrAudioTooLarge is returned for a recording larger than [MaxAudioSize].
	ErrAudioTooLarge = errors.New("the recording is too large")
	// ErrNoModel is returned, if neither the caller names a model nor the provider offers one.
	ErrNoModel = errors.New("the provider offers no transcription model")
)

// Transcriptions is the speech-to-text capability of a provider.
type Transcriptions interface {
	// Models lists the models, which transcribe, the default first. They are not among the models of the
	// completions. The list may be empty, e.g. if a Nago AI Service offers none to the instance.
	Models(subject auth.Subject) iter.Seq2[model.Model, error]

	// Transcribe returns the text of a recording. It blocks until the text is complete; cancelling ctx aborts the
	// request.
	Transcribe(ctx context.Context, subject auth.Subject, opts Options) (Result, error)
}

// Options is a recording and what is known about it.
type Options struct {
	// Model is one of [Transcriptions.Models]. Empty selects the default.
	Model model.ID

	// Audio is the recording.
	Audio Audio

	// Language is what is spoken, as ISO 639-1 code like de. A locale like de-DE is accepted and shortened. Empty
	// lets the model detect it; telling it improves the result of a short recording.
	Language string

	// Keywords are names and terms, which may occur and which the model shall spell like this, e.g. of products or
	// customers.
	Keywords []string

	// Context is text, which surrounds the recording, e.g. the question it answers. It helps the model to recognize
	// the words, but it is no instruction, what to do with them.
	Context string
}

// Audio is a recording. The common formats are FLAC, MP3, MP4, M4A, OGG, WAV and WebM, but not every provider reads
// each of them.
type Audio struct {
	// Name is the file name. Optional, the providers tell the format by its extension, see [Audio.FileName].
	Name string
	// MimeType is the type of the recording, also with parameters like a browser reports it, e.g.
	// audio/webm;codecs=opus.
	MimeType file.Type
	// Open returns the content. It is read and closed once per transcription.
	Open func() (io.ReadCloser, error)
}

// Bytes returns an [Audio.Open] for a recording in memory.
func Bytes(buf []byte) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(buf)), nil }
}

// Type returns the type of the recording without parameters, or an empty one, if it is unknown.
func (a Audio) Type() file.Type {
	t, _, err := mime.ParseMediaType(string(a.MimeType))
	if err != nil {
		return ""
	}

	return file.Type(t)
}

// extensions are the extensions by the type of a recording. Browsers record WebM, or MP4 in the case of Safari, and
// report a video type for some of them.
var extensions = map[file.Type]string{
	"audio/webm":   ".webm",
	"video/webm":   ".webm",
	"audio/mp4":    ".m4a",
	"audio/x-m4a":  ".m4a",
	"audio/m4a":    ".m4a",
	"video/mp4":    ".mp4",
	"audio/mpeg":   ".mp3",
	"audio/mp3":    ".mp3",
	"audio/ogg":    ".ogg",
	"audio/wav":    ".wav",
	"audio/wave":   ".wav",
	"audio/x-wav":  ".wav",
	"audio/flac":   ".flac",
	"audio/x-flac": ".flac",
}

// FileName returns the name of the recording with an extension, because the providers tell the format by it. A name
// without one gets the extension of the type.
func (a Audio) FileName() string {
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = "audio"
	}

	if filepath.Ext(name) == "" {
		name += extensions[a.Type()]
	}

	return name
}

// Read returns the content of the recording. It fails with [ErrNoAudio] or [ErrAudioTooLarge].
func (a Audio) Read() ([]byte, error) {
	if a.Open == nil {
		return nil, ErrNoAudio
	}

	r, err := a.Open()
	if err != nil {
		return nil, fmt.Errorf("cannot open the recording: %w", err)
	}

	defer func() { _ = r.Close() }()

	buf, err := io.ReadAll(io.LimitReader(r, MaxAudioSize+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read the recording: %w", err)
	}

	if len(buf) == 0 {
		return nil, ErrNoAudio
	}

	if len(buf) > MaxAudioSize {
		return nil, ErrAudioTooLarge
	}

	return buf, nil
}

// LanguageCode returns the language without region and script, e.g. de for de-DE, or an empty string for an unknown
// one.
func (o Options) LanguageCode() string {
	code, _, _ := strings.Cut(strings.ReplaceAll(strings.TrimSpace(o.Language), "_", "-"), "-")
	if code = strings.ToLower(code); code == "und" {
		return ""
	}

	return code
}

// Terms returns the keywords without empty and repeated ones.
func (o Options) Terms() []string {
	var res []string
	seen := map[string]bool{}
	for _, k := range o.Keywords {
		if k = strings.TrimSpace(k); k != "" && !seen[k] {
			seen[k] = true
			res = append(res, k)
		}
	}

	return res
}

// Result is the text of a recording.
type Result struct {
	// Text is what has been said. It is empty, if nobody spoke.
	Text string
	// Language is the spoken language, if the provider tells it.
	Language string
	// Model is the model, which has been called, if it is known.
	Model model.ID
	Usage Usage
}

// Usage is what a transcription is billed by: the duration of the recording or the tokens, depending on the model.
// What the provider does not report is zero.
type Usage struct {
	Audio        time.Duration
	InputTokens  int
	OutputTokens int
}
