// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// sharedReader is an opened stream of AsURI without io.Seeker, which counts how often it has been closed.
type sharedReader struct {
	io.Reader
	closed *atomic.Int32
}

func (r sharedReader) Close() error {
	r.closed.Add(1)
	return nil
}

// sharedSeeker is a sharedReader, whose content the link can deliver in parts.
type sharedSeeker struct {
	sharedReader
	io.Seeker
}

// sharedVideo is a sharedSeeker, which tells its media type, see [core.ReaderWithMimeType].
type sharedVideo struct {
	sharedSeeker
}

func (sharedVideo) MimeType() string { return "video/mp4" }

// followPart requests the link like [linkServer.follow], with the given Range header, if not empty.
func (s *linkServer) followPart(link string, sid session.ID, part string) (*http.Response, []byte) {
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
	if part != "" {
		req.Header.Set("Range", part)
	}

	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}

	return resp, body
}

// A link of AsURI answers a request for a part of the content, if the opened stream is an io.Seeker, so that the
// browser can wind a video. A file, which is gone, is not found, any other failure to open it stays an error of the
// server. The owner rule, the media type and the isolation of the content are the same for a part.
func TestShareLinkAnswersPartialRequests(t *testing.T) {
	content := []byte("0123456789\x00\xff")

	var opened, closed atomic.Int32
	seekable := func() sharedSeeker {
		opened.Add(1)
		r := bytes.NewReader(content)
		return sharedSeeker{sharedReader: sharedReader{Reader: r, closed: &closed}, Seeker: r}
	}

	streams := map[string]func() (io.Reader, error){
		"seekable": func() (io.Reader, error) { return seekable(), nil },
		"video":    func() (io.Reader, error) { return sharedVideo{seekable()}, nil },
		"plain": func() (io.Reader, error) {
			opened.Add(1)
			return sharedReader{Reader: bytes.NewReader(content), closed: &closed}, nil
		},
		"gone":   func() (io.Reader, error) { return nil, fmt.Errorf("open blob: %w", fs.ErrNotExist) },
		"broken": func() (io.Reader, error) { return nil, errors.New("disk failure") },
	}

	s := serveLinks(t, func(cfg *application.Configurator) {
		cfg.RootView(".", func(wnd core.Window) core.View {
			shared := core.AutoState[string](wnd)
			views := []core.View{ui.Text(shared.Get())}
			for _, name := range []string{"seekable", "video", "plain", "gone", "broken"} {
				views = append(views, ui.PrimaryButton(func() {
					uri, err := wnd.(sharer).AsURI(streams[name])
					if err != nil {
						shared.Set("share failed: " + err.Error())
						return
					}

					shared.Set("shared " + name + ": " + string(uri))
				}).Title("share "+name))
			}

			return ui.VStack(views...)
		})
	})

	sid := session.ID(strings.Repeat("s", 40))
	other := session.ID(strings.Repeat("o", 40))
	w := nagotest.Dial(t, s.base, ".", nagotest.Session(string(sid)))
	links := map[string]string{}
	for name := range streams {
		w.Click(w.Find(nagotest.Text("share " + name)))
		prefix := "shared " + name + ": "
		links[name] = strings.TrimPrefix(w.Find(nagotest.TextContains(prefix)).Text(), prefix)
	}

	s.learnRefusal(forged(t, links["seekable"]))

	const octets = "application/octet-stream"
	size := len(content)
	tests := []struct {
		name         string
		stream       string
		sid          session.ID
		part         string
		status       int
		want         []byte
		contentRange string
		mediaType    string
	}{
		{name: "first two bytes", stream: "seekable", sid: sid, part: "bytes=0-1", status: 206, want: content[:2], contentRange: fmt.Sprintf("bytes 0-1/%d", size), mediaType: octets},
		{name: "from the middle to the end", stream: "seekable", sid: sid, part: "bytes=4-", status: 206, want: content[4:], contentRange: fmt.Sprintf("bytes 4-%d/%d", size-1, size), mediaType: octets},
		{name: "last three bytes", stream: "seekable", sid: sid, part: "bytes=-3", status: 206, want: content[size-3:], contentRange: fmt.Sprintf("bytes %d-%d/%d", size-3, size-1, size), mediaType: octets},
		{name: "without range", stream: "seekable", sid: sid, status: 200, want: content, mediaType: octets},
		{name: "a part of a video keeps its media type", stream: "video", sid: sid, part: "bytes=0-1", status: 206, want: content[:2], contentRange: fmt.Sprintf("bytes 0-1/%d", size), mediaType: "video/mp4"},
		{name: "a video without range", stream: "video", sid: sid, status: 200, want: content, mediaType: "video/mp4"},
		{name: "a stream without seek ignores the range", stream: "plain", sid: sid, part: "bytes=0-1", status: 200, want: content, mediaType: octets},
		{name: "a stream without seek, without range", stream: "plain", sid: sid, status: 200, want: content, mediaType: octets},
		{name: "a part for another session", stream: "seekable", sid: other, part: "bytes=0-1", status: 404},
		{name: "another session without range", stream: "seekable", sid: other, status: 404},
		{name: "a file, which is gone", stream: "gone", sid: sid, status: 404},
		{name: "a part of a file, which is gone", stream: "gone", sid: sid, part: "bytes=0-1", status: 404},
		{name: "another failure of open", stream: "broken", sid: sid, status: 500},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := s.followPart(links[tt.stream], tt.sid, tt.part)
			if resp.StatusCode != tt.status {
				t.Fatalf("want %d, got %d with %q", tt.status, resp.StatusCode, body)
			}

			if tt.want == nil {
				if tt.sid == other && !bytes.Equal(body, s.refusal) {
					t.Errorf("a refusal must look like an unknown link %q, got %q", s.refusal, body)
				}

				return
			}

			if !bytes.Equal(body, tt.want) {
				t.Errorf("want %q, got %q", tt.want, body)
			}

			if got := resp.Header.Get("Content-Range"); got != tt.contentRange {
				t.Errorf("Content-Range %q, want %q", got, tt.contentRange)
			}

			if got := resp.Header.Get("Content-Type"); got != tt.mediaType {
				t.Errorf("Content-Type %q, want %q", got, tt.mediaType)
			}

			if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Content-Security-Policy") != "sandbox" {
				t.Errorf("the content is not isolated: %v", resp.Header)
			}
		})
	}

	// the client may have the entire body, before the handler returns
	for deadline := time.Now().Add(10 * time.Second); closed.Load() != opened.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d opened streams have been closed", closed.Load(), opened.Load())
		}
	}

	if opened.Load() == 0 {
		t.Error("no stream has been opened")
	}
}
