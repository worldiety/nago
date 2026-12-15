// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package provider

import (
	"io"
	"iter"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/auth"
)

var (
	// TooManyRequests tells you that the rate limiter has kicked in. It is the same value as
	// [completion.TooManyRequests], so the agentic helpers of the completion package can recognize it.
	TooManyRequests = completion.TooManyRequests
)

type ID string

// Provider is the central abstraction around various ai implementations like Anthropic or a local model.
type Provider interface {
	// Identity of this provider, usually based on the used secret ID.
	Identity() ID

	// Name is usually the name of the used secret.
	Name() string

	Description() string

	// Files interface to work with submitting files into the provider and reading generated files back.
	Files() option.Opt[Files]

	// Completions returns the stateless message capability, if the provider supports it. A completion always
	// receives the full history and returns a single assistant turn, like the Anthropic Messages API. The
	// available models are listed by [completion.Completions.Models].
	Completions() option.Opt[completion.Completions]
}

type Files interface {
	All(subject auth.Subject) iter.Seq2[file.File, error]
	FindByID(subject auth.Subject, id file.ID) (option.Opt[file.File], error)
	Delete(subject auth.Subject, id file.ID) error
	Put(subject auth.Subject, opts file.CreateOptions) (file.File, error)
	Get(subject auth.Subject, id file.ID) (option.Opt[io.ReadCloser], error)
}

// InlineFiles is an optional capability of a [Provider] without files of its own, whose API takes a file only
// inline with every request, like Ollama. The AI management then keeps the files of the provider itself and puts
// them into the requests, so that the chat, the file tools and the deletion with a conversation work as with a
// provider which has files, see the package localfiles. Such a provider returns no [Provider.Files].
type InlineFiles interface {
	Provider
	// InlineFiles marks the capability.
	InlineFiles()
}

// Transcriber is an optional capability of a [Provider], which turns speech into text, see [TranscriptionsOf].
//
// It is deliberately not part of the [Provider]: a wrapper, which embeds a provider, hides the capability until it
// implements it itself. So a decorator, which meters or limits the use of AI, is never bypassed by a capability it
// does not know.
type Transcriber interface {
	Provider
	// Transcriptions returns the capability, or none, if the provider has it but not for this configuration.
	Transcriptions() option.Opt[transcription.Transcriptions]
}

// TranscriptionsOf returns the transcriptions of the provider, if it offers them, see [Transcriber].
func TranscriptionsOf(p Provider) option.Opt[transcription.Transcriptions] {
	if t, ok := p.(Transcriber); ok {
		return t.Transcriptions()
	}

	return option.None[transcription.Transcriptions]()
}
