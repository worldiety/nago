// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
)

// ReceiveStream returns a [FileReceiver], which gives all parts as a single stream to receive. It runs on a goroutine
// of its own, which starts with the first part, and reads directly from the connection. See also [ReceiveStreams].
func ReceiveStream(receive func(ctx context.Context, r io.Reader) error) FileReceiver {
	return &streamReceiver{receive: receive, parts: make(chan streamPart), returned: make(chan struct{})}
}

// errStreamReturned tells, that the function of a stream does not need any further part.
var errStreamReturned = errors.New("the stream has been received")

type streamPart struct {
	io.Reader
	done chan error
}

type streamReceiver struct {
	receive func(ctx context.Context, r io.Reader) error
	start   sync.Once
	ctx     context.Context
	cancel  context.CancelCauseFunc

	parts    chan streamPart
	returned chan struct{}
	err      error // valid after returned

	part *streamPart // the current one, only for the goroutine of receive
	read int64       // only changes, while a part is received
}

func (s *streamReceiver) run(ctx context.Context) {
	s.start.Do(func() {
		s.ctx, s.cancel = context.WithCancelCause(ctx)
		go func() {
			defer close(s.returned)

			s.err = protect(func() error { return s.receive(s.ctx, s) })
		}()
	})
}

func (s *streamReceiver) Part(ctx context.Context, offset int64, r io.Reader) error {
	s.run(ctx)

	// the first bytes of a repeated part are already gone
	if skip := s.read - offset; skip > 0 {
		if _, err := io.CopyN(io.Discard, r, skip); err != nil {
			return err
		}
	}

	part := streamPart{Reader: r, done: make(chan error, 1)}
	select {
	case s.parts <- part:
	case <-s.returned:
		return s.result()
	}

	select {
	case err := <-part.done:
		return err
	case <-s.returned:
		return s.result()
	}
}

func (s *streamReceiver) result() error {
	if s.err != nil {
		return s.err
	}

	return errStreamReturned
}

// Read is the reader of receive. It hides, that a connection got lost, by waiting for the repeated part.
func (s *streamReceiver) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}

	for {
		if s.part == nil {
			select {
			case part, ok := <-s.parts:
				if !ok {
					return 0, io.EOF
				}
				s.part = &part
			case <-s.ctx.Done():
				return 0, context.Cause(s.ctx)
			}
		}

		n, err := s.part.Read(p)
		s.read += int64(n)
		if err == io.EOF {
			err = nil
			s.release(nil)
		} else if err != nil {
			s.release(err)
		} else if l, ok := s.part.Reader.(interface{ Len() int }); ok && l.Len() == 0 {
			// ask for the next part, while receive is still busy with this one
			s.release(nil)
		}

		if n > 0 {
			return n, nil
		}
	}
}

func (s *streamReceiver) release(err error) {
	s.part.done <- err
	s.part = nil
}

func (s *streamReceiver) Complete(ctx context.Context) error {
	s.run(ctx)
	close(s.parts)
	<-s.returned
	return s.err
}

func (s *streamReceiver) Abort(cause error) {
	s.start.Do(func() {
		s.cancel = func(error) {}
		close(s.returned)
	})
	s.cancel(cause)
	<-s.returned
}

// maxMemoryFile is the size, up to which a [spooledFile] stays in memory.
const maxMemoryFile = 1 << 20

// receiveCompletely stores each file temporarily for [ImportFilesOptions.OnCompletion].
func (s *selection) receiveCompletely(files []SelectedFile) {
	for _, file := range files {
		if file.Dir {
			continue
		}

		// an error tells, that the file has been canceled already
		_ = file.Receive(&spooledFile{SelectedFile: file, sel: s}, ReceiveOptions{NeedsWindow: true})
	}
}

// spooledFile is a [File], whose content is stored temporarily.
type spooledFile struct {
	SelectedFile
	sel     *selection
	buf     []byte
	temp    *os.File
	removed atomic.Bool
}

func (f *spooledFile) Part(_ context.Context, offset int64, r io.Reader) error {
	if f.SelectedFile.Size <= maxMemoryFile {
		f.buf = make([]byte, f.SelectedFile.Size)
		_, err := io.ReadFull(r, f.buf[offset:])
		return err
	}

	if f.temp == nil {
		temp, err := os.CreateTemp("", "nago-upload-*")
		if err != nil {
			return fmt.Errorf("cannot store an upload: %w", err)
		}

		f.temp = temp
	}

	_, err := io.Copy(io.NewOffsetWriter(f.temp, offset), r)
	return err
}

func (f *spooledFile) Complete(context.Context) error {
	defer f.remove()

	f.sel.completion.Lock()
	defer f.sel.completion.Unlock()

	f.sel.options.OnCompletion([]File{f})
	return nil
}

func (f *spooledFile) Abort(error) {
	f.remove()
}

func (f *spooledFile) remove() {
	if f.temp == nil {
		return // an application, which keeps a small file against the rules, has always been able to read it later
	}

	f.removed.Store(true)
	_ = f.temp.Close()
	if err := os.Remove(f.temp.Name()); err != nil {
		slog.Error("cannot remove the temporary file of an upload", "err", err)
	}

	f.temp = nil
}

func (f *spooledFile) Name() string        { return f.SelectedFile.Name }
func (f *spooledFile) Path() string        { return f.SelectedFile.Path }
func (f *spooledFile) Size() (int64, bool) { return f.SelectedFile.Size, true }

// MimeType is never empty, like the type of a file within a form.
func (f *spooledFile) MimeType() (string, bool) {
	return cmp.Or(f.SelectedFile.MimeType, "application/octet-stream"), true
}

// Open fails for a removed file, which would seem to be empty otherwise.
func (f *spooledFile) Open() (io.ReadCloser, error) {
	if f.removed.Load() {
		return nil, fmt.Errorf("the uploaded file %q is only available during OnCompletion: %w", f.SelectedFile.Name, os.ErrClosed)
	}

	if f.temp == nil {
		return readerReadCloser{bytes.NewReader(f.buf)}, nil
	}

	return os.Open(f.temp.Name())
}

func (f *spooledFile) Transfer(dst io.Writer) (int64, error) {
	r, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer r.Close()

	return io.Copy(dst, r)
}
