// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"archive/zip"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"go.wdy.de/nago/presentation/core"
)

// linkTransfer writes the content of a link. The client must be able to tell a complete content from a part of it,
// even though its source, e.g. an S3 store, may fail at any time.
type linkTransfer struct {
	w       http.ResponseWriter
	started bool // the status has been sent and is final

	size    int64 // the promised Content-Length, or 0 if unknown
	written int64
	last    []byte // the last promised byte, which waits for the end of the source
}

// Write hands p over to the client. It is not an [io.ReaderFrom] on purpose, so that started and last are reliable.
func (t *linkTransfer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil // would already send the status
	}

	if t.last != nil {
		return 0, http.ErrContentLength
	}

	send := p
	if t.size > 0 && t.written+int64(len(p)) == t.size {
		// a source may fail at its very end, e.g. due to a wrong checksum, when the client already has everything
		send = p[:len(p)-1]
		t.last = []byte{p[len(p)-1]}
	}

	if len(send) > 0 {
		t.started = true
		if n, err := t.w.Write(send); err != nil {
			t.written += int64(n)
			return n, err
		}
	}

	t.written += int64(len(p))
	return len(p), nil
}

// sendFile sends a single file.
func (t *linkTransfer) sendFile(file core.File) error {
	if size, ok := file.Size(); ok && size > 0 {
		t.size = size
		t.w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}

	if _, err := file.Transfer(t); err != nil {
		return fmt.Errorf("cannot transfer file %q: %w", file.Name(), err)
	}

	if t.size > 0 && t.written != t.size {
		return fmt.Errorf("file %q ended after %d of %d bytes", file.Name(), t.written, t.size)
	}

	if t.last != nil {
		t.started = true
		if _, err := t.w.Write(t.last); err != nil {
			return fmt.Errorf("cannot transfer the end of file %q: %w", file.Name(), err)
		}
	}

	return nil
}

// sendZip sends the files as a zip archive.
func (t *linkTransfer) sendZip(files []core.File) error {
	now := time.Now()
	archive := zip.NewWriter(t)
	for _, file := range files {
		entry, err := archive.CreateHeader(&zip.FileHeader{
			Name:     file.Name(),
			Method:   zip.Deflate,
			Modified: now,
		})
		if err != nil {
			return fmt.Errorf("cannot create zip entry %q: %w", file.Name(), err)
		}

		if _, err := file.Transfer(entry); err != nil {
			return fmt.Errorf("cannot transfer file %q into zip: %w", file.Name(), err)
		}
	}

	// only a complete archive gets its directory, without which it is not valid
	if err := archive.Close(); err != nil {
		return fmt.Errorf("cannot complete zip: %w", err)
	}

	return nil
}

// fail answers with an error status, as long as nothing has been sent. Afterwards it panics with
// [http.ErrAbortHandler], because the client only notices an aborted connection. After an ordinary end of the response
// it would take the part for the entire content.
func (t *linkTransfer) fail(err error) {
	if t.started {
		panic(http.ErrAbortHandler)
	}

	// otherwise the browser would store the error as the file
	t.w.Header().Del("Content-Disposition")

	status := http.StatusInternalServerError
	if errors.Is(err, fs.ErrNotExist) {
		// the content is gone, which is no failure of the server
		status = http.StatusNotFound
	}

	http.Error(t.w, http.StatusText(status), status)
}
