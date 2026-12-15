// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package localfiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"os"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/data"
)

// copyProvider is a provider with files of its own, of which the store keeps a copy. A provider does not give back
// every file it took, e.g. Anthropic and OpenAI keep an uploaded attachment to themselves, see
// [file.ErrNotDownloadable], but the chat shows the attachments of a conversation, also after a reload.
type copyProvider struct {
	provider.Provider
	files copyFiles
}

func (p copyProvider) Files() option.Opt[provider.Files] {
	return option.Some[provider.Files](p.files)
}

// Transcriptions are those of the provider. They keep no files.
func (p copyProvider) Transcriptions() option.Opt[transcription.Transcriptions] {
	return provider.TranscriptionsOf(p.Provider)
}

// copyFiles are the files of a provider, of which the store keeps a copy. The copy is written before the upload and
// deleted with the file, thus it lives as long as the conversation, which uploaded it, see the filecleanup package.
type copyFiles struct {
	provider.Files
	store    *Store
	provider provider.ID
}

// copyID is the id of the entry of the copy of a file of a provider. A file of the store itself has no slash in its
// id, thus the ids never collide.
func copyID(prov provider.ID, id file.ID) file.ID {
	return file.ID("copy/" + string(prov) + "/" + string(id))
}

// Put stores the content as a copy and uploads the copy, so that the content is read only once, as an
// [OpenedFile] of a tool allows. A copy, which cannot be recorded after the upload, is given up, because the upload
// itself succeeded: the chat then just shows no preview of the file.
func (f copyFiles) Put(subject auth.Subject, opts file.CreateOptions) (file.File, error) {
	if opts.Open == nil {
		return f.Files.Put(subject, opts)
	}

	r, err := opts.Open()
	if err != nil {
		return file.File{}, err
	}

	key := "copy_" + data.RandIdent[string]()
	size, err := blob.Write(f.store.blobs, key, r)
	_ = r.Close()
	if err != nil {
		_ = f.store.blobs.Delete(context.Background(), key)
		return file.File{}, fmt.Errorf("cannot keep a copy of the file: %w", err)
	}

	upload := opts
	upload.Open = func() (io.ReadCloser, error) {
		optReader, err := f.store.blobs.NewReader(context.Background(), key)
		if err != nil {
			return nil, err
		}

		if optReader.IsNone() {
			return nil, fmt.Errorf("copy of the file: %w", os.ErrNotExist)
		}

		return optReader.Unwrap(), nil
	}

	created, err := f.Files.Put(subject, upload)
	if err != nil {
		_ = f.store.blobs.Delete(context.Background(), key)
		return created, err
	}

	e := Entry{
		ID:        copyID(f.provider, created.ID),
		Provider:  f.provider,
		Name:      opts.Name,
		MimeType:  opts.MimeType,
		Size:      size,
		CreatedAt: f.store.now(),
		Blob:      key,
	}

	f.store.mutex.Lock()
	defer f.store.mutex.Unlock()

	if err := f.store.repo.Save(e); err != nil {
		_ = f.store.blobs.Delete(context.Background(), key)
		slog.Error("cannot record the copy of an uploaded file", "provider", f.provider, "file", created.ID, "err", err)
	}

	return created, nil
}

// Get reads the copy, and only without one the file of the provider, which may not give it back.
func (f copyFiles) Get(subject auth.Subject, id file.ID) (option.Opt[io.ReadCloser], error) {
	optEntry, err := f.store.repo.FindByID(copyID(f.provider, id))
	if err != nil {
		return option.None[io.ReadCloser](), err
	}

	if optEntry.IsSome() {
		optReader, err := f.store.blobs.NewReader(context.Background(), optEntry.Unwrap().blobKey())
		if err != nil || optReader.IsSome() {
			return optReader, err
		}
	}

	return f.Files.Get(subject, id)
}

// Delete deletes the file of the provider and its copy. The copy is deleted in any case, because the file is due
// for deletion, even if the provider failed to delete it this time.
func (f copyFiles) Delete(subject auth.Subject, id file.ID) error {
	err := f.Files.Delete(subject, id)
	if cerr := f.store.deleteCopy(f.provider, id); cerr != nil {
		err = errors.Join(err, cerr)
	}

	return err
}

func (f copyFiles) All(subject auth.Subject) iter.Seq2[file.File, error] {
	return f.Files.All(subject)
}

func (f copyFiles) FindByID(subject auth.Subject, id file.ID) (option.Opt[file.File], error) {
	return f.Files.FindByID(subject, id)
}

// deleteCopy deletes the copy of a file of a provider, if there is one.
func (s *Store) deleteCopy(prov provider.ID, id file.ID) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	optEntry, err := s.repo.FindByID(copyID(prov, id))
	if err != nil {
		return err
	}

	if optEntry.IsNone() {
		return nil
	}

	if err := s.blobs.Delete(context.Background(), optEntry.Unwrap().blobKey()); err != nil {
		return err
	}

	return s.repo.DeleteByID(optEntry.Unwrap().ID)
}
