// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package localfiles

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"strings"
	"testing"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob"
)

// remoteFiles are the files of a provider like Anthropic, which keeps an uploaded file to itself.
type remoteFiles struct {
	content   map[file.ID]string
	deleteErr error
}

func (r *remoteFiles) All(auth.Subject) iter.Seq2[file.File, error] {
	return func(yield func(file.File, error) bool) {
		for id := range r.content {
			if !yield(file.File{ID: id}, nil) {
				return
			}
		}
	}
}

func (r *remoteFiles) FindByID(_ auth.Subject, id file.ID) (option.Opt[file.File], error) {
	if _, ok := r.content[id]; !ok {
		return option.None[file.File](), nil
	}
	return option.Some(file.File{ID: id}), nil
}

func (r *remoteFiles) Delete(_ auth.Subject, id file.ID) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	if _, ok := r.content[id]; !ok {
		return fmt.Errorf("file %s: %w", id, os.ErrNotExist)
	}
	delete(r.content, id)
	return nil
}

func (r *remoteFiles) Put(_ auth.Subject, opts file.CreateOptions) (file.File, error) {
	rd, err := opts.Open()
	if err != nil {
		return file.File{}, err
	}
	defer rd.Close()
	buf, err := io.ReadAll(rd)
	if err != nil {
		return file.File{}, err
	}
	id := file.ID(fmt.Sprintf("file_%d", len(r.content)+1))
	r.content[id] = string(buf)
	return file.File{ID: id, Name: opts.Name, MimeType: opts.MimeType}, nil
}

func (r *remoteFiles) Get(auth.Subject, file.ID) (option.Opt[io.ReadCloser], error) {
	return option.None[io.ReadCloser](), file.ErrNotDownloadable
}

// remoteProvider has files of its own.
type remoteProvider struct {
	fakeProvider
	files *remoteFiles
}

func (p remoteProvider) Files() option.Opt[provider.Files] {
	return option.Some[provider.Files](p.files)
}

func newRemote(id provider.ID) remoteProvider {
	return remoteProvider{fakeProvider: fakeProvider{id: id, last: &completion.Options{}}, files: &remoteFiles{content: map[file.ID]string{}}}
}

func readAll(t *testing.T, files provider.Files, id file.ID) (string, error) {
	t.Helper()
	optReader, err := files.Get(nil, id)
	if err != nil {
		return "", err
	}
	if optReader.IsNone() {
		return "", os.ErrNotExist
	}
	defer optReader.Unwrap().Close()
	buf, err := io.ReadAll(optReader.Unwrap())
	return string(buf), err
}

// An uploaded file is read once from its source, reaches the provider and can be read again through the copy,
// although the provider keeps it to itself.
func TestCopyOfAnUploadedFile(t *testing.T) {
	store := newStore()
	remote := newRemote("anthropic")
	p, _ := store.Decorate(remote)
	files := p.Files().Unwrap()

	opened := 0
	f, err := files.Put(nil, file.CreateOptions{Name: "logo.png", MimeType: file.PNG, Open: func() (io.ReadCloser, error) {
		opened++
		if opened > 1 {
			return nil, errors.New("the source of a tool may be read only once")
		}
		return io.NopCloser(strings.NewReader("png")), nil
	}})
	if err != nil {
		t.Fatal(err)
	}

	if remote.files.content[f.ID] != "png" {
		t.Fatalf("the provider must get the content, got %q", remote.files.content[f.ID])
	}

	if got, err := readAll(t, files, f.ID); err != nil || got != "png" {
		t.Fatalf("the copy must be readable, got %q, %v", got, err)
	}

	// the store of an inline provider shares the repository, but never lists a copy
	inline, _ := store.Decorate(inlineFake{fakeProvider{id: "anthropic", last: &completion.Options{}}})
	for f, err := range inline.Files().Unwrap().All(nil) {
		t.Fatalf("an inline provider must not list a copy, got %+v, %v", f, err)
	}

	if err := files.Delete(nil, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := remote.files.content[f.ID]; ok {
		t.Fatal("the file of the provider must be deleted")
	}
	if _, err := readAll(t, files, f.ID); !errors.Is(err, file.ErrNotDownloadable) {
		t.Fatalf("the copy must be deleted with the file, got %v", err)
	}
}

// A file without a copy, e.g. uploaded before the store kept copies, is read from the provider.
func TestFileWithoutCopy(t *testing.T) {
	store := newStore()
	remote := newRemote("openai")
	remote.files.content["file_old"] = "old"
	p, _ := store.Decorate(remote)

	if _, err := readAll(t, p.Files().Unwrap(), "file_old"); !errors.Is(err, file.ErrNotDownloadable) {
		t.Fatalf("the provider must be asked, got %v", err)
	}
}

// The copy is deleted, even if the provider fails to delete its file this time; the error is reported, so that the
// deletion is tried again later.
func TestCopyIsDeletedIfTheProviderFails(t *testing.T) {
	store := newStore()
	remote := newRemote("anthropic")
	p, _ := store.Decorate(remote)
	files := p.Files().Unwrap()

	f, err := files.Put(nil, file.CreateOptions{Name: "a.png", MimeType: file.PNG, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("a")), nil
	}})
	if err != nil {
		t.Fatal(err)
	}

	remote.files.deleteErr = errors.New("provider unavailable")
	if err := files.Delete(nil, f.ID); err == nil {
		t.Fatal("the failure of the provider must be reported")
	}

	if _, err := readAll(t, files, f.ID); !errors.Is(err, file.ErrNotDownloadable) {
		t.Fatalf("the copy must be deleted, got %v", err)
	}
}

// A failed upload leaves no copy behind.
func TestFailedUploadLeavesNoCopy(t *testing.T) {
	store := newStore()
	p, _ := store.Decorate(failingProvider{newRemote("anthropic")})

	if _, err := p.Files().Unwrap().Put(nil, file.CreateOptions{Name: "a.png", Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("a")), nil
	}}); err == nil {
		t.Fatal("the failure must be reported")
	}

	for e, err := range store.repo.All() {
		t.Fatalf("no entry must be left, got %+v, %v", e, err)
	}
	for key, err := range store.blobs.List(t.Context(), blob.ListOptions{}) {
		t.Fatalf("no content must be left, got %q, %v", key, err)
	}
}

type failingProvider struct{ remoteProvider }

func (p failingProvider) Files() option.Opt[provider.Files] {
	return option.Some[provider.Files](failingFiles{p.files})
}

type failingFiles struct{ *remoteFiles }

func (failingFiles) Put(auth.Subject, file.CreateOptions) (file.File, error) {
	return file.File{}, errors.New("upload failed")
}
