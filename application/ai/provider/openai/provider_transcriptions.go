// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"cmp"
	"context"
	"encoding/json"
	"iter"
	"slices"
	"strings"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/auth"
)

var _ provider.Transcriber = (*openaiProvider)(nil)

// Transcriptions returns the speech-to-text capability. A service with fixed models, see [Endpoint.Models], has none,
// because nothing tells, which of its models transcribe.
func (p *openaiProvider) Transcriptions() option.Opt[transcription.Transcriptions] {
	if p.models != nil {
		return option.None[transcription.Transcriptions]()
	}

	return option.Some[transcription.Transcriptions](openaiTranscriptions{parent: p})
}

// openaiTranscriptions implements [transcription.Transcriptions] on top of POST /audio/transcriptions, which other
// servers like vLLM offer as well.
type openaiTranscriptions struct {
	parent *openaiProvider
}

// defaultTranscriptionModel is the model OpenAI recommends. It is the only one, which takes the keywords apart from
// the prompt.
const defaultTranscriptionModel = "gpt-transcribe"

var (
	// transcriptionModelMarkers identify the models, which transcribe a recording, also those of other servers, e.g.
	// Qwen3-ASR or Voxtral of a vLLM.
	transcriptionModelMarkers = []string{"transcribe", "whisper", "-asr", "voxtral"}
	// nonTranscriptionModelMarkers identify those among them, which need another API or answer something else: live
	// audio, speech and the labels of the speakers.
	nonTranscriptionModelMarkers = []string{"realtime", "live", "tts", "diarize"}
)

func isTranscriptionModel(id string) bool {
	id = strings.ToLower(id)
	contains := func(marker string) bool { return strings.Contains(id, marker) }
	return slices.ContainsFunc(transcriptionModelMarkers, contains) && !slices.ContainsFunc(nonTranscriptionModelMarkers, contains)
}

// Models lists the models of the API, which recognizably transcribe, the recommended one first.
func (t openaiTranscriptions) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	return func(yield func(model.Model, error) bool) {
		models, err := t.parent.client().ListModels()
		if err != nil {
			yield(model.Model{}, err)
			return
		}

		rank := func(m apiModel) int {
			if m.ID == defaultTranscriptionModel {
				return 0
			}
			return 1
		}

		slices.SortFunc(models, func(a, b apiModel) int {
			return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a.ID, b.ID))
		})

		today := t.parent.now().UTC().Format(time.DateOnly)
		for _, m := range models {
			if !isTranscriptionModel(m.ID) || (m.ShutdownDate != "" && m.ShutdownDate <= today) {
				continue
			}

			if !yield(model.Model{ID: model.ID(m.ID), Name: m.ID}, nil) {
				return
			}
		}
	}
}

// Transcribe sends the recording and returns its text.
func (t openaiTranscriptions) Transcribe(ctx context.Context, subject auth.Subject, opts transcription.Options) (transcription.Result, error) {
	audio, err := opts.Audio.Read()
	if err != nil {
		return transcription.Result{}, err
	}

	if opts.Model == "" {
		for m, err := range t.Models(subject) {
			if err != nil {
				return transcription.Result{}, err
			}

			opts.Model = m.ID
			break
		}

		if opts.Model == "" {
			return transcription.Result{}, transcription.ErrNoModel
		}
	}

	resp, err := t.parent.client().CreateTranscription(ctx, transcriptionFields(opts), opts.Audio.FileName(), string(opts.Audio.Type()), audio)
	if err != nil {
		return transcription.Result{}, err
	}

	return resp.result(opts.Model), nil
}

// formField is a field of a multipart form. A name may repeat.
type formField struct {
	name  string
	value string
}

func transcriptionFields(opts transcription.Options) []formField {
	// json is the only format, which every model answers
	fields := []formField{{"model", string(opts.Model)}, {"response_format", "json"}}
	if lang := opts.LanguageCode(); lang != "" {
		fields = append(fields, formField{"language", lang})
	}

	prompt := strings.TrimSpace(opts.Context)
	terms := opts.Terms()
	if strings.HasPrefix(string(opts.Model), defaultTranscriptionModel) {
		for _, term := range terms {
			fields = append(fields, formField{"keywords[]", term})
		}
	} else if len(terms) > 0 {
		// The other models only know the prompt. Whisper reads nothing but its end, thus the terms come last.
		prompt = strings.TrimSpace(prompt + "\n" + strings.Join(terms, ", "))
	}

	if prompt != "" {
		fields = append(fields, formField{"prompt", prompt})
	}

	return fields
}

// apiTranscription is the answer in the format json.
type apiTranscription struct {
	Text string `json:"text"`
	// Language is a name or a code, as servers of others report it, Languages is what OpenAI reports.
	Language  string `json:"language"`
	Languages []struct {
		Code string `json:"code"`
	} `json:"languages"`
	// Usage is either of the type tokens or of the type duration. Servers of others report nothing or something else.
	Usage json.RawMessage `json:"usage"`
}

func (a apiTranscription) result(m model.ID) transcription.Result {
	res := transcription.Result{Text: strings.TrimSpace(a.Text), Language: a.Language, Model: m}
	if res.Language == "" && len(a.Languages) > 0 {
		res.Language = a.Languages[0].Code
	}

	var usage struct {
		Seconds      float64 `json:"seconds"`
		InputTokens  int     `json:"input_tokens"`
		OutputTokens int     `json:"output_tokens"`
	}

	// an unknown usage must not cost the text
	if json.Unmarshal(a.Usage, &usage) == nil {
		res.Usage = transcription.Usage{
			Audio:        time.Duration(usage.Seconds * float64(time.Second)),
			InputTokens:  usage.InputTokens,
			OutputTokens: usage.OutputTokens,
		}
	}

	return res
}
