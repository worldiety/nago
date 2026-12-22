// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// remoteFile is a file of another server, whose transfer ends with err, after content has been delivered.
type remoteFile struct {
	name    string
	content []byte
	size    int64 // 0 is unknown
	err     error
}

func (f remoteFile) Name() string             { return f.name }
func (f remoteFile) MimeType() (string, bool) { return "application/x-test", true }
func (f remoteFile) Size() (int64, bool)      { return f.size, f.size != 0 }

func (f remoteFile) Open() (io.ReadCloser, error) {
	return io.NopCloser(io.MultiReader(bytes.NewReader(f.content), brokenReader{f.err})), nil
}

func (f remoteFile) Transfer(dst io.Writer) (int64, error) {
	r, err := f.Open()
	if err != nil {
		return 0, err
	}

	// an empty write must not start the response
	if _, err := dst.Write(nil); err != nil {
		return 0, err
	}

	return io.Copy(dst, r)
}

// brokenReader fails at once, or is at its end without err.
type brokenReader struct{ err error }

func (r brokenReader) Read([]byte) (int, error) {
	if r.err == nil {
		return 0, io.EOF
	}

	return 0, r.err
}

// fetch requests the link like [linkServer.follow], but also returns the header. The error is the one, which a client
// gets, if the answer is not complete.
func (s *linkServer) fetch(link string, sid session.ID) (*http.Response, []byte, error) {
	s.t.Helper()

	ref, err := url.Parse(link)
	if err != nil {
		s.t.Fatalf("invalid link %q: %v", link, err)
	}

	base, _ := url.Parse(s.base)
	req, err := http.NewRequest(http.MethodGet, base.ResolveReference(ref).String(), nil)
	if err != nil {
		s.t.Fatal(err)
	}

	req.AddCookie(cookieOf(sid))
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	return resp, body, err
}

// A client can tell a complete transfer from one, which failed: either by the status, as long as nothing has been sent,
// or by the aborted connection. Otherwise, it would keep a part as the entire file.
func TestLinkTellsIncompleteTransfer(t *testing.T) {
	// random bytes do not become smaller within a zip
	content := make([]byte, 1<<20)
	rng := rand.NewChaCha8([32]byte{1})
	_, _ = rng.Read(content)
	size := int64(len(content))
	lost := errors.New("connection to the store has been lost")
	gone := fmt.Errorf("open blob: %w", fs.ErrNotExist)

	const complete, aborted = 200, 0 // or the status of the error
	file := func(name string, content []byte, size int64, err error) core.File {
		return remoteFile{name: name, content: content, size: size, err: err}
	}

	tests := []struct {
		name   string
		files  []core.File
		want   int
		length int64 // expected Content-Length, if complete
	}{
		{"complete", []core.File{file("a", content, size, nil)}, complete, size},
		{"fails before the first byte", []core.File{file("a", nil, size, lost)}, 500, 0},
		{"fails after 1 MiB", []core.File{file("a", content, size+1, lost)}, aborted, 0},
		{"fails after the last byte", []core.File{file("a", content, size, lost)}, aborted, 0},
		{"fails within the buffer of the server", []core.File{file("a", content[:10], size, lost)}, aborted, 0},
		{"ends too early", []core.File{file("a", content, size+1, nil)}, aborted, 0},
		{"ends before the first byte", []core.File{file("a", nil, size, nil)}, 500, 0},
		{"longer than its size", []core.File{file("a", content, size-1, nil)}, aborted, 0},
		{"gone", []core.File{file("a", nil, size, gone)}, 404, 0},

		{"unknown size, complete", []core.File{file("a", content, 0, nil)}, complete, -1},
		{"unknown size, fails before the first byte", []core.File{file("a", nil, 0, lost)}, 500, 0},
		{"unknown size, fails after 1 MiB", []core.File{file("a", content, 0, lost)}, aborted, 0},
		{"unknown size, fails within the buffer of the server", []core.File{file("a", content[:10], 0, lost)}, aborted, 0},
		{"unknown size, empty", []core.File{file("a", nil, 0, nil)}, complete, 0},
		{"empty", []core.File{core.MemFile{Filename: "a"}}, complete, 0},

		{"zip, complete", []core.File{file("a", content, size, nil), file("b", content[:9], 0, nil)}, complete, -1},
		{"zip, first entry fails before the first byte", []core.File{file("a", nil, size, lost), file("b", content, size, nil)}, 500, 0},
		{"zip, first entry fails after 1 MiB", []core.File{file("a", content, size+1, lost), file("b", content, size, nil)}, aborted, 0},
		{"zip, second entry fails before its first byte", []core.File{file("a", content, size, nil), file("b", nil, size, lost)}, aborted, 0},
		{"zip, second entry fails after 1 MiB", []core.File{file("a", content, size, nil), file("b", content, size+1, lost)}, aborted, 0},
		{"zip, last entry is gone", []core.File{file("a", content, size, nil), file("b", nil, 0, gone)}, aborted, 0},
	}

	s := serveLinks(t, func(cfg *application.Configurator) {
		cfg.RootView(".", func(wnd core.Window) core.View {
			shared := core.AutoState[string](wnd)
			views := []core.View{ui.Text(shared.Get())}
			for i, tt := range tests {
				views = append(views, ui.PrimaryButton(func() {
					wnd.ExportFiles(core.ExportFilesOptions{ID: strconv.Itoa(i), Files: tt.files})
				}).Title(fmt.Sprintf("export %d.", i)))
				views = append(views, ui.PrimaryButton(func() {
					uri, err := wnd.(sharer).AsURI(func() (io.Reader, error) { return tt.files[0].Open() })
					if err != nil {
						shared.Set("share failed: " + err.Error())
						return
					}

					shared.Set(fmt.Sprintf("shared %d: %s", i, uri))
				}).Title(fmt.Sprintf("share %d.", i)))
			}

			return ui.VStack(views...)
		})
	})

	sid := session.ID(strings.Repeat("s", 40))
	w := nagotest.Dial(t, s.base, ".", nagotest.Session(string(sid)))
	expect := func(t *testing.T, link string, want int) (*http.Response, []byte) {
		t.Helper()

		resp, body, err := s.fetch(link, sid)
		if want == aborted {
			if err == nil {
				t.Fatalf("an incomplete transfer looks complete: %d with %d bytes", resp.StatusCode, len(body))
			}

			return nil, nil
		}

		if err != nil {
			t.Fatal(err)
		}

		if resp.StatusCode != want {
			t.Fatalf("want %d, got %d with %d bytes", want, resp.StatusCode, len(body))
		}

		if want != complete {
			if text := http.StatusText(want) + "\n"; string(body) != text {
				t.Errorf("want %q, got %q", text, body)
			}

			if v := resp.Header.Get("Content-Disposition"); v != "" {
				t.Errorf("the error would be stored as the file: %q", v)
			}
		}

		return resp, body
	}

	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w.Click(w.Find(nagotest.Text(fmt.Sprintf("export %d.", i))))
			resp, body := expect(t, lastResource(t, w), tt.want)
			if tt.want != complete {
				return
			}

			if resp.ContentLength != tt.length {
				t.Errorf("want Content-Length %d, got %d", tt.length, resp.ContentLength)
			}

			got := map[string][]byte{"a": body}
			if len(tt.files) > 1 {
				r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
				if err != nil {
					t.Fatal(err)
				}

				got = map[string][]byte{}
				for _, f := range r.File {
					entry, err := r.Open(f.Name)
					if err != nil {
						t.Fatal(err)
					}

					if got[f.Name], err = io.ReadAll(entry); err != nil {
						t.Fatal(err)
					}
				}
			}

			if len(got) != len(tt.files) {
				t.Errorf("want %d files, got %d", len(tt.files), len(got))
			}

			for _, f := range tt.files {
				var want bytes.Buffer
				if _, err := f.Transfer(&want); err != nil {
					t.Fatal(err)
				}

				if !bytes.Equal(got[f.Name()], want.Bytes()) {
					t.Errorf("file %s: want %d bytes, got %d other ones", f.Name(), want.Len(), len(got[f.Name()]))
				}
			}
		})
	}

	// a stream without seek has no size, thus it fails in the same way
	for i, tt := range tests {
		if f, ok := tt.files[0].(remoteFile); !ok || f.size != 0 || len(tt.files) > 1 {
			continue
		}

		t.Run("shared, "+tt.name, func(t *testing.T) {
			w.Click(w.Find(nagotest.Text(fmt.Sprintf("share %d.", i))))
			prefix := fmt.Sprintf("shared %d: ", i)
			_, body := expect(t, strings.TrimPrefix(w.Find(nagotest.TextContains(prefix)).Text(), prefix), tt.want)
			if want := tt.files[0].(remoteFile).content; tt.want == complete && !bytes.Equal(body, want) {
				t.Errorf("want %d bytes, got %d other ones", len(want), len(body))
			}
		})
	}
}
