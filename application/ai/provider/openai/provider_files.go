// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"strings"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/xtime"
)

var _ provider.Files = (*openaiFiles)(nil)

// openaiFiles implements [provider.Files] on top of the Files API of OpenAI. A request references an uploaded file
// by its id, see [completion.Source.FileID], so its content is sent to OpenAI only once. The files are listed by
// the purpose of the provider, thus the files of a fine-tuning or a batch stay out of sight.
type openaiFiles struct {
	parent *openaiProvider
}

func (f *openaiFiles) client() *Client {
	return f.parent.client()
}

func (f *openaiFiles) All(subject auth.Subject) iter.Seq2[file.File, error] {
	return func(yield func(file.File, error) bool) {
		stopped := false
		err := f.client().ListFiles(string(f.parent.purpose), func(m apiFile) bool {
			if !yield(intoFile(m), nil) {
				stopped = true
				return false
			}
			return true
		})

		if err != nil && !stopped {
			yield(file.File{}, err)
		}
	}
}

func (f *openaiFiles) FindByID(subject auth.Subject, id file.ID) (option.Opt[file.File], error) {
	m, err := f.client().GetFile(string(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return option.None[file.File](), nil
		}

		return option.None[file.File](), err
	}

	return option.Some(intoFile(m)), nil
}

func (f *openaiFiles) Delete(subject auth.Subject, id file.ID) error {
	return f.client().DeleteFile(string(id))
}

func (f *openaiFiles) Put(subject auth.Subject, opts file.CreateOptions) (file.File, error) {
	if opts.Open == nil {
		return file.File{}, fmt.Errorf("no content to upload")
	}

	reader, err := opts.Open()
	if err != nil {
		return file.File{}, err
	}
	defer reader.Close()

	mimeType := opts.MimeType
	if mimeType == "" {
		mimeType = typeOf(opts.Name)
	}

	purpose := opts.Purpose
	if purpose == "" {
		purpose = f.parent.purpose
	}

	m, err := f.client().UploadFile(uploadName(opts.Name, mimeType), string(mimeType), string(purpose), reader)
	if err != nil {
		return file.File{}, err
	}

	res := intoFile(m)
	if mimeType != "" {
		res.MimeType = mimeType
	}

	return res, nil
}

// Get streams the content of a file. OpenAI refuses the download of the files of some purposes, which yields
// [file.ErrNotDownloadable].
func (f *openaiFiles) Get(subject auth.Subject, id file.ID) (option.Opt[io.ReadCloser], error) {
	rc, err := f.client().DownloadFile(string(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return option.None[io.ReadCloser](), nil
		}

		return option.None[io.ReadCloser](), err
	}

	return option.Some(rc), nil
}

func intoFile(m apiFile) file.File {
	return file.File{
		ID:        file.ID(m.ID),
		Name:      m.FileName,
		MimeType:  typeOf(m.FileName),
		CreatedAt: xtime.UnixMilliseconds(m.CreatedAt * 1000),
	}
}

// knownTypes are the types, which a file name tells by its extension.
var knownTypes = []file.Type{file.PNG, file.JPEG, file.GIF, file.WEBP, file.PDF, file.DOCX, file.PPTX, file.XLSX, file.Text, file.Markdown, file.CSV, file.JSON, file.XML}

// typeOf returns the type of a file by the extension of its name, or nothing for an unknown extension. The API keeps
// no type, but the extension decides, how OpenAI reads the file.
func typeOf(name string) file.Type {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == ".jpeg" {
		return file.JPEG
	}

	for _, t := range knownTypes {
		if t.Ext() == ext {
			return t
		}
	}

	return ""
}

// uploadName returns the name of the file, with the extension of its type, if it has none, because OpenAI tells the
// type of a file by its extension.
func uploadName(name string, mimeType file.Type) string {
	if name == "" {
		name = "file"
	}

	if filepath.Ext(name) == "" {
		name += mimeType.Ext()
	}

	return name
}
