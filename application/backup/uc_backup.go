// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package backup

import (
	"archive/zip"
	"compress/flate"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"time"

	"go.wdy.de/nago/auth"
)

// NewBackup returns a [Backup] of the data directory of s. It first copies the [Source] directories, each at a moment
// of its own, and then the other files as they are, except the local ones. Thus, a file, which a database refers to,
// is rather there twice than missing, if it is replaced meanwhile. The backup runs while the application keeps
// working. It keeps only the names of the entries in memory.
func NewBackup(s Settings) Backup {
	return func(ctx context.Context, subject auth.Subject, dst io.Writer) (err error) {
		if err := subject.Audit(PermBackup); err != nil {
			return err
		}

		slog.Info("backup", "action", "started", "userID", subject.ID(), "userEMail", subject.Email())

		var sources []Source
		if s.Sources != nil {
			if sources, err = s.Sources(); err != nil {
				return fmt.Errorf("cannot get the sources of the backup: %w", err)
			}
		}

		w := &zipWriter{zip: zip.NewWriter(dst), ctx: ctx, createdAt: time.Now()}
		// the files are often compressed already, e.g. images, thus a high compression would cost much time for little
		w.zip.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
			return flate.NewWriter(out, flate.BestSpeed)
		})

		defer func() {
			if e := w.zip.Close(); e != nil && err == nil {
				err = e
			}
		}()

		sourceDirs := map[string]bool{}
		for _, src := range sources {
			if !validName(src.Dir) || isLocal(s.Local, src.Dir) {
				return fmt.Errorf("invalid directory of a source of the backup: %q", src.Dir)
			}

			sourceDirs[src.Dir] = true
			slog.Info("backup", "action", "source started", "dir", src.Dir)
			err := src.Copy(ctx, func(name string, size int64, r io.Reader) error {
				if !validName(name) {
					return fmt.Errorf("invalid name of a file of %s: %q", src.Dir, name)
				}

				return w.add(path.Join(src.Dir, name), size, r)
			})

			if err != nil {
				return fmt.Errorf("cannot back up %s: %w", src.Dir, err)
			}
		}

		err = walkFiles(ctx, s.DataDir, func(rel string, d fs.DirEntry) bool {
			if isLocal(s.Local, rel) {
				return true
			}

			return d.IsDir() && sourceDirs[rel]
		}, w.add)

		if err != nil {
			return fmt.Errorf("cannot back up the data directory: %w", err)
		}

		manifest := Manifest{
			Format:      manifestFormat,
			Version:     manifestVersion,
			Application: s.Application,
			CreatedAt:   w.createdAt,
			Files:       w.files,
			Bytes:       w.bytes,
		}

		buf, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return err
		}

		mw, err := w.zip.CreateHeader(w.header(manifestName))
		if err != nil {
			return err
		}

		if _, err := mw.Write(buf); err != nil {
			return err
		}

		slog.Info("backup", "action", "complete", "files", w.files, "bytes", w.bytes)
		return nil
	}
}

// CopyDir returns the Copy of a [Source], which copies the files of dir as they are, except those, for which skip,
// which may be nil, returns true. It suits a directory, whose files are replaced, but never changed, e.g. by renaming
// a temporary file, which skip leaves out.
func CopyDir(dir string, skip func(name string) bool) func(ctx context.Context, add AddFunc) error {
	return func(ctx context.Context, add AddFunc) error {
		return walkFiles(ctx, dir, func(rel string, d fs.DirEntry) bool {
			return skip != nil && !d.IsDir() && skip(rel)
		}, add)
	}
}

// walkFiles calls add for every regular file below dir, in lexical order, except those, for which skip returns true.
// skip of a directory skips its files. It leaves out other files, e.g. symbolic links, and files, which disappear
// meanwhile. A missing dir has no files.
func walkFiles(ctx context.Context, dir string, skip func(rel string, d fs.DirEntry) bool, add AddFunc) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}

		if rel == "." {
			return nil
		}

		rel = filepath.ToSlash(rel)
		if skip(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}

			return nil
		}

		if d.IsDir() {
			return nil
		}

		if !d.Type().IsRegular() {
			slog.Warn("backup", "action", "file left out, which is no regular file", "file", rel, "type", d.Type().String())
			return nil
		}

		f, err := os.Open(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			return err
		}

		defer f.Close()

		info, err := f.Stat()
		if err != nil {
			return err
		}

		return add(rel, info.Size(), f)
	})
}

// zipWriter writes the files of the data directory into a zip file.
type zipWriter struct {
	zip       *zip.Writer
	ctx       context.Context
	createdAt time.Time
	files     int64
	bytes     int64
}

func (w *zipWriter) header(name string) *zip.FileHeader {
	h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: w.createdAt}
	h.SetMode(0600)
	return h
}

// add writes the file at rel of the data directory. A file, which changes meanwhile, is written as it is read.
func (w *zipWriter) add(rel string, size int64, r io.Reader) error {
	if err := w.ctx.Err(); err != nil {
		return err
	}

	fw, err := w.zip.CreateHeader(w.header(dataPrefix + rel))
	if err != nil {
		return err
	}

	n, err := io.Copy(fw, r)
	if err != nil {
		return fmt.Errorf("cannot copy %s: %w", rel, err)
	}

	if n != size {
		slog.Info("backup", "action", "file changed while copying", "file", rel, "expected", size, "copied", n)
	}

	w.files++
	w.bytes += n
	return nil
}
