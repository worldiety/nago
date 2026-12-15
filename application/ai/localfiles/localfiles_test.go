// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package localfiles

import (
	"bytes"
	"context"
	"errors"
	"io"
	"iter"
	"os"
	"strings"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob/mem"
	"go.wdy.de/nago/pkg/data/json"
)

// fakeProvider has no files; it records the options of its last completion.
type fakeProvider struct {
	id   provider.ID
	last *completion.Options
}

func (p fakeProvider) Identity() provider.ID             { return p.id }
func (p fakeProvider) Name() string                      { return string(p.id) }
func (p fakeProvider) Description() string               { return "" }
func (p fakeProvider) Files() option.Opt[provider.Files] { return option.None[provider.Files]() }
func (p fakeProvider) Completions() option.Opt[completion.Completions] {
	return option.Some[completion.Completions](fakeCompletions{last: p.last})
}

// inlineFake takes files only inline.
type inlineFake struct{ fakeProvider }

func (inlineFake) InlineFiles() {}

type fakeCompletions struct{ last *completion.Options }

func (c fakeCompletions) Models(auth.Subject) iter.Seq2[model.Model, error] { return nil }
func (c fakeCompletions) Complete(_ context.Context, _ auth.Subject, opts completion.Options) (completion.Result, error) {
	*c.last = opts
	return completion.Result{}, nil
}
func (c fakeCompletions) Stream(context.Context, auth.Subject, completion.Options) iter.Seq2[completion.Delta, error] {
	return nil
}

func newStore() *Store {
	return New(json.NewSloppyJSONRepository[Entry, file.ID](mem.NewBlobStore("entries")), mem.NewBlobStore("blobs"))
}

func put(t *testing.T, files provider.Files, name string, content string) file.File {
	t.Helper()
	f, err := files.Put(nil, file.CreateOptions{Name: name, MimeType: file.PNG, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(content)), nil
	}})
	if err != nil {
		t.Fatal(err)
	}

	return f
}

// Only a provider, which takes files inline, gets the files of the store; any other keeps what it has.
func TestDecorateOnlyInlineProviders(t *testing.T) {
	store := newStore()

	plain := fakeProvider{id: "anthropic", last: &completion.Options{}}
	if p, _ := store.Decorate(plain); p.Files().IsSome() {
		t.Fatal("a provider without the capability must stay as it is")
	}

	inline := inlineFake{fakeProvider{id: "ollama", last: &completion.Options{}}}
	if p, _ := store.Decorate(inline); p.Files().IsNone() || p.Identity() != "ollama" {
		t.Fatal("an inline provider must get files and keep its identity")
	}
}

type speech struct{ transcription.Transcriptions }

// speakingFake transcribes and keeps files, speakingInlineFake transcribes and takes them inline.
type speakingFake struct{ remoteProvider }

func (speakingFake) Transcriptions() option.Opt[transcription.Transcriptions] {
	return option.Some[transcription.Transcriptions](speech{})
}

type speakingInlineFake struct{ inlineFake }

func (speakingInlineFake) Transcriptions() option.Opt[transcription.Transcriptions] {
	return option.Some[transcription.Transcriptions](speech{})
}

// metered is a decorator from before the transcription.
type metered struct{ provider.Provider }

// The files of a provider have nothing to do with its speech, which thus stays. A wrapper, which does not know it, hides
// it, so that nobody gets around a meter.
func TestTranscriptionsAreKept(t *testing.T) {
	store := newStore()
	for _, p := range []provider.Provider{speakingFake{newRemote("openai")}, speakingInlineFake{inlineFake{fakeProvider{id: "ollama"}}}} {
		decorated, err := store.Decorate(p)
		if err != nil || provider.TranscriptionsOf(decorated).IsNone() {
			t.Fatalf("%T lost its transcriptions: %v", p, err)
		}

		if decorated, err = store.Decorate(metered{p}); err != nil || provider.TranscriptionsOf(decorated).IsSome() {
			t.Fatalf("%T must not get around its meter: %v", p, err)
		}
	}

	if decorated, _ := store.Decorate(newRemote("anthropic")); provider.TranscriptionsOf(decorated).IsSome() {
		t.Fatal("a provider without transcriptions must not get any")
	}
}

// The files of a provider are stored, listed, read and deleted, and stay invisible to another provider.
func TestFilesOfAProvider(t *testing.T) {
	store := newStore()
	ollama, _ := store.Decorate(inlineFake{fakeProvider{id: "ollama", last: &completion.Options{}}})
	other, _ := store.Decorate(inlineFake{fakeProvider{id: "other", last: &completion.Options{}}})
	files := ollama.Files().Unwrap()

	f := put(t, files, "logo.png", "png")
	if f.ID == "" || f.Name != "logo.png" || f.MimeType != file.PNG {
		t.Fatalf("unexpected file %+v", f)
	}

	optReader, err := files.Get(nil, f.ID)
	if err != nil || optReader.IsNone() {
		t.Fatalf("the file must be readable, got %v", err)
	}
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, optReader.Unwrap())
	_ = optReader.Unwrap().Close()
	if buf.String() != "png" {
		t.Fatalf("unexpected content %q", buf.String())
	}

	n := 0
	for _, err := range files.All(nil) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 1 {
		t.Fatalf("expected one file, got %d", n)
	}

	if opt, err := other.Files().Unwrap().FindByID(nil, f.ID); err != nil || opt.IsSome() {
		t.Fatalf("another provider must not see the file, got %v", err)
	}
	if opt, err := other.Files().Unwrap().Get(nil, f.ID); err != nil || opt.IsSome() {
		t.Fatalf("another provider must not read the file, got %v", err)
	}
	if err := other.Files().Unwrap().Delete(nil, f.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("another provider must not delete the file, got %v", err)
	}

	if err := files.Delete(nil, f.ID); err != nil {
		t.Fatal(err)
	}
	if opt, err := files.FindByID(nil, f.ID); err != nil || opt.IsSome() {
		t.Fatalf("a deleted file must be gone, got %v", err)
	}
	if err := files.Delete(nil, f.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleting an unknown file must report it as not existing, got %v", err)
	}
}

// A request gets the content of the files of the provider, and of an unknown provider; a file of another provider is
// left to the provider, and a missing one becomes a text.
func TestCompleteInlinesTheFiles(t *testing.T) {
	store := newStore()
	last := &completion.Options{}
	ollama, _ := store.Decorate(inlineFake{fakeProvider{id: "ollama", last: last}})
	f := put(t, ollama.Files().Unwrap(), "logo.png", "png")

	ref := func(id file.ID, prov string) completion.Media {
		return completion.Media{MimeType: file.PNG, Name: "logo.png", Source: completion.Source{FileID: option.Some(id), Provider: prov}}
	}

	_, err := ollama.Completions().Unwrap().Complete(context.Background(), nil, completion.Options{Messages: []completion.Message{{Role: completion.User, Content: []completion.Content{
		ref(f.ID, "ollama"),
		ref(f.ID, ""),
		ref("file_foreign", "anthropic"),
		ref("file_gone", "ollama"),
	}}}})
	if err != nil {
		t.Fatal(err)
	}

	content := last.Messages[0].Content
	for _, i := range []int{0, 1} {
		if m, ok := content[i].(completion.Media); !ok || string(m.Source.Data) != "png" || m.Source.FileID.IsSome() || m.Name != "logo.png" {
			t.Fatalf("block %d: the own file must be inline, got %#v", i, content[i])
		}
	}
	if m, ok := content[2].(completion.Media); !ok || m.Source.FileID.IsNone() {
		t.Fatalf("a file of another provider must be left to the provider, got %#v", content[2])
	}
	if text, ok := content[3].(completion.Text); !ok || !strings.Contains(text.Text, "not available") {
		t.Fatalf("a missing file must become a text, got %#v", content[3])
	}
}
