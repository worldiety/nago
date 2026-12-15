// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package localfiles keeps the files of the providers in nago.
//
// A provider, whose API takes a file only inline with every request, like Ollama, see [provider.InlineFiles], gets
// [provider.Files], which store the files in nago, and completions, which put the files of the provider into the
// request as inline data. Thus the chat, the file tools and the deletion of the files with their conversation work as
// with a provider which has files of its own.
//
// Of the files of any other provider, the store keeps a copy, because a provider does not give back every file it
// took, e.g. Anthropic and OpenAI keep an uploaded attachment to themselves. The Get of the files of the provider reads
// the copy, thus the chat shows the attachments of a conversation, and the Delete deletes it with the file.
package localfiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"sync"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/xtime"
)

// Entry describes a stored file. Its content is in the blob store under its id.
type Entry struct {
	ID        file.ID     `json:"id"`
	Provider  provider.ID `json:"provider"`
	Name      string      `json:"name,omitempty"`
	MimeType  file.Type   `json:"mimeType,omitempty"`
	Size      int64       `json:"size"`
	CreatedAt time.Time   `json:"createdAt"`
	// Blob is the key of the content in the blob store, if it is not the id, which is the case for the copy of a file
	// of a provider with files of its own, see copyFiles.
	Blob string `json:"blob,omitempty"`
}

// blobKey returns the key of the content in the blob store.
func (e Entry) blobKey() string {
	if e.Blob != "" {
		return e.Blob
	}

	return string(e.ID)
}

func (e Entry) Identity() file.ID {
	return e.ID
}

func (e Entry) WithIdentity(id file.ID) Entry {
	e.ID = id
	return e
}

// Repository holds the entries of the stored files.
type Repository = data.Repository[Entry, file.ID]

// Store keeps the files of all decorated providers: the entries in a repository, the content in a blob store.
type Store struct {
	repo  Repository
	blobs blob.Store
	now   func() time.Time
	mutex sync.Mutex
}

// New creates a store. The blobs should be a file store, because attachments may be large.
func New(repo Repository, blobs blob.Store) *Store {
	return &Store{repo: repo, blobs: blobs, now: time.Now}
}

// Decorate gives a provider with [provider.InlineFiles] files of its own, kept by the store, and puts them into its
// requests. Of the files of a provider with files of its own, the store keeps a copy, see copyFiles. Any other
// provider is returned as it is. Apply it before every other decorator, because only the provider itself tells its
// capability.
func (s *Store) Decorate(p provider.Provider) (provider.Provider, error) {
	if optFiles := p.Files(); optFiles.IsSome() {
		return copyProvider{Provider: p, files: copyFiles{Files: optFiles.Unwrap(), store: s, provider: p.Identity()}}, nil
	}

	if _, ok := p.(provider.InlineFiles); !ok {
		return p, nil
	}

	return inlineProvider{Provider: p, store: s}, nil
}

// inlineProvider is a provider, whose files the store keeps.
type inlineProvider struct {
	provider.Provider
	store *Store
}

func (p inlineProvider) Files() option.Opt[provider.Files] {
	return option.Some[provider.Files](files{store: p.store, provider: p.Identity()})
}

// Transcriptions are those of the provider. They keep no files.
func (p inlineProvider) Transcriptions() option.Opt[transcription.Transcriptions] {
	return provider.TranscriptionsOf(p.Provider)
}

func (p inlineProvider) Completions() option.Opt[completion.Completions] {
	inner := p.Provider.Completions()
	if inner.IsNone() {
		return inner
	}

	return option.Some[completion.Completions](inlineCompletions{Completions: inner.Unwrap(), store: p.store, provider: p.Identity()})
}

// inlineCompletions puts the files of the provider into every request.
type inlineCompletions struct {
	completion.Completions
	store    *Store
	provider provider.ID
}

func (c inlineCompletions) Complete(ctx context.Context, subject auth.Subject, opts completion.Options) (completion.Result, error) {
	opts.Messages = c.store.inline(ctx, opts.Messages, c.provider)
	return c.Completions.Complete(ctx, subject, opts)
}

func (c inlineCompletions) Stream(ctx context.Context, subject auth.Subject, opts completion.Options) iter.Seq2[completion.Delta, error] {
	opts.Messages = c.store.inline(ctx, opts.Messages, c.provider)
	return c.Completions.Stream(ctx, subject, opts)
}

// inline replaces the file references of the provider, and those of an unknown provider, by the content of the
// file. A file, which is not in the store anymore, becomes a text, which tells the model so. The file references
// of another provider are left to the provider, see [completion.ForProvider].
func (s *Store) inline(ctx context.Context, messages []completion.Message, prov provider.ID) []completion.Message {
	return completion.MapContent(messages, func(c completion.Content) (completion.Content, bool) {
		m, ok := c.(completion.Media)
		if !ok || m.Source.FileID.IsNone() || (m.Source.Provider != "" && m.Source.Provider != string(prov)) {
			return c, false
		}

		data, err := s.read(ctx, prov, m.Source.FileID.Unwrap())
		if err != nil {
			name := m.Name
			if name == "" {
				name = string(m.Source.FileID.Unwrap())
			}

			return completion.Text{Text: fmt.Sprintf("[attachment %q (%s) is not available anymore]", name, m.MimeType)}, true
		}

		return completion.Media{MimeType: m.MimeType, Name: m.Name, Source: completion.Source{Data: data}}, true
	})
}

// read returns the content of a file of the provider.
func (s *Store) read(ctx context.Context, prov provider.ID, id file.ID) ([]byte, error) {
	if _, err := s.entry(prov, id); err != nil {
		return nil, err
	}

	optReader, err := s.blobs.NewReader(ctx, string(id))
	if err != nil {
		return nil, err
	}

	if optReader.IsNone() {
		return nil, fmt.Errorf("content of file %s: %w", id, os.ErrNotExist)
	}

	r := optReader.Unwrap()
	defer r.Close()

	return io.ReadAll(r)
}

// entry returns the entry of a file of the provider, or an error wrapping [os.ErrNotExist].
func (s *Store) entry(prov provider.ID, id file.ID) (Entry, error) {
	optEntry, err := s.repo.FindByID(id)
	if err != nil {
		return Entry{}, err
	}

	if optEntry.IsNone() || optEntry.Unwrap().Provider != prov {
		return Entry{}, fmt.Errorf("file %s: %w", id, os.ErrNotExist)
	}

	return optEntry.Unwrap(), nil
}

// files are the files of one provider in the store.
type files struct {
	store    *Store
	provider provider.ID
}

func (f files) All(subject auth.Subject) iter.Seq2[file.File, error] {
	return func(yield func(file.File, error) bool) {
		for e, err := range f.store.repo.All() {
			if err != nil {
				yield(file.File{}, err)
				return
			}

			// a copy belongs to a provider with files of its own, see copyFiles
			if e.Provider != f.provider || e.Blob != "" {
				continue
			}

			if !yield(toFile(e), nil) {
				return
			}
		}
	}
}

func (f files) FindByID(subject auth.Subject, id file.ID) (option.Opt[file.File], error) {
	e, err := f.store.entry(f.provider, id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return option.None[file.File](), nil
		}

		return option.None[file.File](), err
	}

	return option.Some(toFile(e)), nil
}

func (f files) Put(subject auth.Subject, opts file.CreateOptions) (file.File, error) {
	if opts.Open == nil {
		return file.File{}, fmt.Errorf("no content to store")
	}

	r, err := opts.Open()
	if err != nil {
		return file.File{}, err
	}
	defer r.Close()

	id := file.ID("file_" + data.RandIdent[string]())
	size, err := blob.Write(f.store.blobs, string(id), r)
	if err != nil {
		return file.File{}, fmt.Errorf("cannot store file: %w", err)
	}

	e := Entry{ID: id, Provider: f.provider, Name: opts.Name, MimeType: opts.MimeType, Size: size, CreatedAt: f.store.now()}

	f.store.mutex.Lock()
	defer f.store.mutex.Unlock()

	if err := f.store.repo.Save(e); err != nil {
		_ = f.store.blobs.Delete(context.Background(), string(id))
		return file.File{}, fmt.Errorf("cannot store file: %w", err)
	}

	return toFile(e), nil
}

func (f files) Get(subject auth.Subject, id file.ID) (option.Opt[io.ReadCloser], error) {
	if _, err := f.store.entry(f.provider, id); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return option.None[io.ReadCloser](), nil
		}

		return option.None[io.ReadCloser](), err
	}

	return f.store.blobs.NewReader(context.Background(), string(id))
}

func (f files) Delete(subject auth.Subject, id file.ID) error {
	if _, err := f.store.entry(f.provider, id); err != nil {
		return err
	}

	f.store.mutex.Lock()
	defer f.store.mutex.Unlock()

	if err := f.store.blobs.Delete(context.Background(), string(id)); err != nil {
		return err
	}

	return f.store.repo.DeleteByID(id)
}

func toFile(e Entry) file.File {
	return file.File{ID: e.ID, Name: e.Name, MimeType: e.MimeType, CreatedAt: xtime.UnixMilliseconds(e.CreatedAt.UnixMilli())}
}
