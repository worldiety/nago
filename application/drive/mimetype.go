// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package drive

import (
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/worldiety/option"
	"go.wdy.de/nago/pkg/blob"
)

// mimeType asks the system for the media type of the blob. If that is not possible, e.g. because the blob is not
// stored locally, it is derived from the first bytes and the name.
func mimeType(store blob.Store, key, name string, head []byte) string {
	mt, err := systemMimeType(store, key)
	if err == nil {
		return mt
	}

	if !errors.Is(err, errNoLocalFile) {
		slog.Warn("cannot detect the media type with the tool of the system", "err", err)
	}

	mt, _, _ = strings.Cut(http.DetectContentType(head), ";")
	switch mt {
	case "application/octet-stream", "text/plain", "text/xml", "application/zip":
		// the content only tells the container, e.g. of an office document
		if byName, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))), ";"); byName != "" {
			return byName
		}
	}

	return mt
}

var errNoLocalFile = errors.New("the blob is not a local file")

func systemMimeType(store blob.Store, key string) (string, error) {
	type filer interface {
		LocalFile(key string) (option.Opt[string], error)
	}

	lf, ok := store.(filer)
	if !ok {
		return "", errNoLocalFile
	}

	optFname, err := lf.LocalFile(key)
	if err != nil {
		return "", err
	}

	if optFname.IsNone() {
		return "", os.ErrNotExist
	}

	return systemTool.ask(optFname.Unwrap())
}

const (
	// maxFileProcesses is how many processes of the tool run at the same time.
	maxFileProcesses = 4

	// maxFilesPerProcess keeps the command line short.
	maxFilesPerProcess = 100
)

var systemTool = &fileTool{slots: make(chan struct{}, maxFileProcesses)}

// fileTool is the program file of the system. Starting it for each file by itself takes longer than everything else, what
// is needed to store a small file. Thus, a process looks at all files, which are waiting.
type fileTool struct {
	slots   chan struct{}
	mutex   sync.Mutex
	waiting []*fileQuestion
}

type fileQuestion struct {
	fname string
	mt    string
	err   error
	done  chan struct{}
}

// ask returns the media type of the local file.
func (t *fileTool) ask(fname string) (string, error) {
	q := &fileQuestion{fname: fname, done: make(chan struct{})}
	t.mutex.Lock()
	t.waiting = append(t.waiting, q)
	t.mutex.Unlock()

	// Whoever asks, also takes care of others. There are never more questions than those who are going to do so, thus
	// each question is answered.
	t.slots <- struct{}{}
	t.answerWaiting()
	<-t.slots

	<-q.done
	return q.mt, q.err
}

func (t *fileTool) answerWaiting() {
	t.mutex.Lock()
	n := min(len(t.waiting), maxFilesPerProcess)
	questions := t.waiting[:n:n]
	t.waiting = t.waiting[n:]
	t.mutex.Unlock()

	if n == 0 {
		return
	}

	defer func() {
		for _, q := range questions {
			close(q.done)
		}
	}()

	args := []string{"--mime"}
	for _, q := range questions {
		args = append(args, q.fname)
	}

	buf, err := exec.Command("file", args...).CombinedOutput()
	if err != nil {
		err = fmt.Errorf("cannot exec file cmd: %s, %w", string(buf), err)
	}

	types := parseFileOutput(string(buf), questions)
	for _, q := range questions {
		mt, ok := types[q.fname]
		switch {
		case err != nil:
			q.err = err
		case !ok:
			q.err = fmt.Errorf("cannot process exec file cmd result %s: %s", q.fname, string(buf))
		default:
			q.mt = mt
		}
	}
}

// parseFileOutput returns the media types by the names of the files. A line looks like "name: image/png; charset=binary",
// but there are more of them for some files, e.g. for each architecture of a program.
func parseFileOutput(out string, questions []*fileQuestion) map[string]string {
	asked := make(map[string]bool, len(questions))
	for _, q := range questions {
		asked[q.fname] = true
	}

	types := make(map[string]string, len(questions))
	for line := range strings.Lines(out) {
		for i := 0; i < len(line); i++ {
			if line[i] != ':' || !asked[line[:i]] {
				continue
			}

			// Strip the RFC 6838 parameters, so that the value matches canonical types like "image/png". The tool
			// explains a problem instead, if it cannot read the file.
			mt, _, _ := strings.Cut(line[i+1:], ";")
			mt = strings.TrimSpace(mt)
			if _, ok := types[line[:i]]; !ok && strings.Contains(mt, "/") && !strings.Contains(mt, " ") {
				types[line[:i]] = mt
			}

			break
		}
	}

	return types
}
