// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package session

import (
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/user"
)

// A session, which moves to another provider, keeps telling which provider holds its earlier files: the history
// held before the marks existed counts as held with the provider of the session, new files get the provider of
// the turn.
func TestAppendMarksTheProviderOfFiles(t *testing.T) {
	uc, _, _ := newTestUseCases(t)
	subject := user.SU()
	fake := &fakeCompletions{}

	session, err := uc.Create(subject, CreateOptions{Model: model.ID("fake-model"), ProviderHint: "nais"})
	if err != nil {
		t.Fatal(err)
	}

	attachment := func(id file.ID) completion.Content {
		return completion.Media{MimeType: file.PDF, Source: completion.Source{FileID: option.Some(id)}}
	}

	// a turn of an application, which does not tell its provider yet
	if _, err := uc.Append(subject, session.ID, AppendOptions{Completions: fake, Input: []completion.Content{attachment("f-old")}}); err != nil {
		t.Fatal(err)
	}

	updated, err := uc.Append(subject, session.ID, AppendOptions{Completions: fake, Provider: "anthropic", Input: []completion.Content{attachment("f-new")}})
	if err != nil {
		t.Fatal(err)
	}

	sent := fake.lastOptions.Messages
	if got := sent[0].Content[0].(completion.Media).Source.Provider; got != "nais" {
		t.Fatalf("an earlier file must count as held with the provider of the session, got %q", got)
	}
	if got := sent[len(sent)-1].Content[0].(completion.Media).Source.Provider; got != "anthropic" {
		t.Fatalf("a new file must carry the provider of the turn, got %q", got)
	}

	if got := updated.Messages[0].Content[0].(completion.Media).Source.Provider; got != "nais" {
		t.Fatalf("the mark must be persisted, got %q", got)
	}
}
