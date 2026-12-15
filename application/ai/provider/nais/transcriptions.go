// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nais

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/xhttp"
)

// serviceProvider is the Anthropic provider speaking to the service, and what the Messages API does not know.
type serviceProvider struct {
	provider.Provider
	transcriptions transcriptions
}

var _ provider.Transcriber = serviceProvider{}

// Transcriptions returns the speech-to-text capability. Whether the service offers a model for it to this instance,
// only its models tell, see [transcription.Transcriptions.Models].
func (p serviceProvider) Transcriptions() option.Opt[transcription.Transcriptions] {
	return option.Some[transcription.Transcriptions](p.transcriptions)
}

// kindTranscription is the kind of the models, which transcribe. The service lists them only on request, so that they
// are not taken for chat models.
const kindTranscription = "transcription"

// transcriptions implements [transcription.Transcriptions] with the endpoint of the service, which is the one of
// OpenAI: POST /v1/audio/transcriptions. A keyword is always a field of its own, because the service knows, how the
// provider behind it takes them.
type transcriptions struct {
	endpoint string
	http     *http.Client
}

func (t transcriptions) request(path string) *xhttp.Request {
	return xhttp.NewRequest().
		Client(t.http).
		URL(t.endpoint + path).
		Timeout(t.http.Timeout).
		Retry(2).
		Assert2xx(true).
		ToLimit(32 * 1024 * 1024)
}

// Models lists the transcription models of the tenant, the default first. A service, which does not know them yet,
// lists its chat models, which are left out.
func (t transcriptions) Models(subject auth.Subject) iter.Seq2[model.Model, error] {
	return func(yield func(model.Model, error) bool) {
		var list struct {
			Data []struct {
				ID   string `json:"id"`
				Name string `json:"display_name"`
				Kind string `json:"kind"`
			} `json:"data"`
		}

		if err := t.request("/v1/models").Query("kind", kindTranscription).ToJSON(&list).Get(); err != nil {
			yield(model.Model{}, callError(err))
			return
		}

		for _, m := range list.Data {
			if m.Kind != kindTranscription {
				continue
			}

			if !yield(model.Model{ID: model.ID(m.ID), Name: m.Name}, nil) {
				return
			}
		}
	}
}

// Transcribe sends the recording and returns its text. Without a model, the service takes the first transcription
// model of the tenant.
func (t transcriptions) Transcribe(ctx context.Context, subject auth.Subject, opts transcription.Options) (transcription.Result, error) {
	audio, err := opts.Audio.Read()
	if err != nil {
		return transcription.Result{}, err
	}

	body, contentType, err := transcriptionForm(opts, audio)
	if err != nil {
		return transcription.Result{}, err
	}

	var resp struct {
		Text      string `json:"text"`
		Model     string `json:"model"`
		Languages []struct {
			Code string `json:"code"`
		} `json:"languages"`
		Usage struct {
			Seconds      float64 `json:"seconds"`
			InputTokens  int     `json:"input_tokens"`
			OutputTokens int     `json:"output_tokens"`
		} `json:"usage"`
	}

	err = t.request("/v1/audio/transcriptions").
		Context(ctx).
		Header("Content-Type", contentType).
		Body(func() (io.Reader, error) { return bytes.NewReader(body), nil }).
		ToJSON(&resp).
		Post()
	if err != nil {
		return transcription.Result{}, callError(err)
	}

	res := transcription.Result{
		Text:  strings.TrimSpace(resp.Text),
		Model: model.ID(resp.Model),
		Usage: transcription.Usage{
			Audio:        time.Duration(resp.Usage.Seconds * float64(time.Second)),
			InputTokens:  resp.Usage.InputTokens,
			OutputTokens: resp.Usage.OutputTokens,
		},
	}

	if len(resp.Languages) > 0 {
		res.Language = resp.Languages[0].Code
	}

	return res, nil
}

// transcriptionForm encodes the recording as multipart form and returns it with its content type.
func transcriptionForm(opts transcription.Options, audio []byte) ([]byte, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	fields := [][2]string{{"model", string(opts.Model)}, {"language", opts.LanguageCode()}, {"prompt", strings.TrimSpace(opts.Context)}}
	for _, term := range opts.Terms() {
		fields = append(fields, [2]string{"keywords[]", term})
	}

	for _, f := range fields {
		if f[1] == "" {
			continue
		}

		if err := mw.WriteField(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}

	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", multipart.FileContentDisposition("file", opts.Audio.FileName()))
	if t := opts.Audio.Type(); t != "" {
		header.Set("Content-Type", string(t))
	}

	part, err := mw.CreatePart(header)
	if err != nil {
		return nil, "", err
	}

	if _, err := part.Write(audio); err != nil {
		return nil, "", err
	}

	if err := mw.Close(); err != nil {
		return nil, "", err
	}

	return buf.Bytes(), mw.FormDataContentType(), nil
}

// callError returns the error of a call, see [Error]. A rate limit is also [provider.TooManyRequests], an exhausted
// budget is not, because waiting does not help.
func callError(err error) error {
	err = asError(err)

	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusTooManyRequests && e.Code != CodeBudgetExhausted {
		return fmt.Errorf("%w: %w", provider.TooManyRequests, err)
	}

	return err
}
