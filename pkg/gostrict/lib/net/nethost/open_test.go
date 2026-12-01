// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nethost_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"go.wdy.de/nago/pkg/gostrict/lib/net/nethost"
)

// TestOpenAddress is the table of the addresses of an open connection: what is sent, as it is written, next to what is
// no such address.
func TestOpenAddress(t *testing.T) {
	for _, tt := range []struct {
		path, want string
	}{
		{"https://cewe.de/sitemap.xml", "https://cewe.de/sitemap.xml"},
		{"http://foto.example", "http://foto.example"},
		{"https://foto.example/s?z=1&a=%20", "https://foto.example/s?z=1&a=%20"},
		{"https://foto.example/a%2Fb", "https://foto.example/a%2Fb"},
		{"https://foto.example/a b/ä", "https://foto.example/a%20b/%C3%A4"},
		{"https://foto.example/a%2Fb c", "https://foto.example/a%2Fb%20c"},
		{"https://foto.example/s?q=a b&r=%C3%A4", "https://foto.example/s?q=a%20b&r=%C3%A4"},
		{"https://foto.example/a#teil", "https://foto.example/a"},
		{"https://foto.example/a?b=1#teil", "https://foto.example/a?b=1"},
		{"https://foto.example:8443/(a)*[b]!", "https://foto.example:8443/(a)*[b]!"},
		{"HTTPS://Foto.example/x", "https://Foto.example/x"},
		// no such address
		{"/sitemap.xml", ""},
		{"foto.example/x", ""},
		{"ftp://foto.example/", ""},
		{"https://u:p@foto.example/", ""},
		{"https://u@foto.example/", ""},
		{"https:///x", ""},
		{"https://", ""},
		{"https://foto.example/a%zz", ""},
		{"https://foto.example/a%2", ""},
		{"https://foto.example/a\nb", ""},
		{`https://foto\example/`, ""},
		{"https://foto.example:x/", ""},
		{"", ""},
	} {
		u, ok := nethost.OpenAddress(tt.path)
		got := ""
		if ok {
			got = u.String()
		}
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("%q: got %q %v, want %q", tt.path, got, ok, tt.want)
		}
	}
}

// TestOpenConnection is the table of the requests of an open connection. Each row, which is not sent, stands next to a
// row, which is, mostly the same request of a connection with an address.
func TestOpenConnection(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(countingHandler(&hits, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.Method+" "+r.RequestURI)
	}))
	t.Cleanup(srv.Close)
	const (
		open  = "open"
		fixed = "fixed"
		both  = "open with an address"
	)
	for _, tt := range []struct {
		name string
		conn string
		fn   string
		// args are the arguments of fn, in which {srv} is the address of the server
		args   []any
		end    string
		hits   int32
		route  string
		stored string
	}{
		{name: "GET", conn: open, fn: "Send", args: []any{"GET", "{srv}/sitemap.xml"}, end: "ok|200||GET /sitemap.xml|", hits: 1, route: "*"},
		{name: "an empty method is GET", conn: open, fn: "Send", args: []any{"", "{srv}/x"}, end: "ok|200||GET /x|", hits: 1, route: "*"},
		{name: "HEAD", conn: open, fn: "Send", args: []any{"HEAD", "{srv}/x"}, end: "ok|200|||", hits: 1, route: "*"},
		{name: "the query comes behind the query of the address", conn: open, fn: "Query", args: []any{"{srv}/s?z=1&a=%20", "b", "2"}, end: "ok|200||GET /s?z=1&a=%20&b=2|", hits: 1, route: "*"},
		{name: "the same key stays twice", conn: open, fn: "Query", args: []any{"{srv}/s?x=1", "x", "2"}, end: "ok|200||GET /s?x=1&x=2|", hits: 1, route: "*"},
		{name: "a connection with an address replaces the key", conn: fixed, fn: "Query", args: []any{"/s", "x", "2"}, end: "ok|200||GET /api/s?x=2|", hits: 1},
		{name: "an encoding stays", conn: open, fn: "Send", args: []any{"GET", "{srv}/a%2Fb"}, end: "ok|200||GET /a%2Fb|", hits: 1, route: "*"},
		{name: "what must be encoded is encoded", conn: open, fn: "Send", args: []any{"GET", "{srv}/a b/ä"}, end: "ok|200||GET /a%20b/%C3%A4|", hits: 1, route: "*"},
		{name: "the fragment is dropped", conn: open, fn: "Send", args: []any{"GET", "{srv}/a#teil"}, end: "ok|200||GET /a|", hits: 1, route: "*"},
		{name: "a sink keeps the answer", conn: open, fn: "Download", args: []any{"{srv}/file", "sink"}, end: "ok|200|||", hits: 1, route: "*", stored: "GET /file"},
		{name: "HEAD with a sink stores nothing", conn: open, fn: "Transfer", args: []any{"HEAD", "{srv}/file", "", "", "sink", "", int32(0)}, end: "ok|200|||", hits: 1, route: "*", stored: ""},
		{name: "POST", conn: open, fn: "Send", args: []any{"POST", "{srv}/x"}, end: "failed|0|the method is not allowed||"},
		{name: "PUT", conn: open, fn: "Send", args: []any{"PUT", "{srv}/x"}, end: "failed|0|the method is not allowed||"},
		{name: "PATCH", conn: open, fn: "Send", args: []any{"PATCH", "{srv}/x"}, end: "failed|0|the method is not allowed||"},
		{name: "DELETE", conn: open, fn: "Send", args: []any{"DELETE", "{srv}/x"}, end: "failed|0|the method is not allowed||"},
		{name: "POST of a connection with an address", conn: fixed, fn: "Send", args: []any{"POST", "/x"}, end: "ok|200||POST /api/x|", hits: 1},
		{name: "a body", conn: open, fn: "Transfer", args: []any{"GET", "{srv}/x", "a", "", "", "", int32(0)}, end: "failed|0|an open connection sends no content||", route: "*"},
		{name: "a source", conn: open, fn: "Transfer", args: []any{"GET", "{srv}/x", "", "source", "", "", int32(0)}, end: "failed|0|an open connection sends no content||", route: "*"},
		{name: "a part", conn: open, fn: "GetForm", args: []any{"{srv}/x", "v"}, end: "failed|0|an open connection sends no content||", route: "*"},
		{name: "a body of a connection with an address", conn: fixed, fn: "Transfer", args: []any{"GET", "/x", "a", "", "", "", int32(0)}, end: "ok|200||GET /api/x|", hits: 1},
		{name: "a part of a connection with an address", conn: fixed, fn: "GetForm", args: []any{"/x", "v"}, end: "ok|200||GET /api/x|", hits: 1},
		{name: "a relative path", conn: open, fn: "Send", args: []any{"GET", "/sitemap.xml"}, end: "failed|0|the address is not valid||"},
		{name: "without a scheme", conn: open, fn: "Send", args: []any{"GET", "foto.example/x"}, end: "failed|0|the address is not valid||"},
		{name: "ftp", conn: open, fn: "Send", args: []any{"GET", "ftp://foto.example/"}, end: "failed|0|the address is not valid||"},
		{name: "a user", conn: open, fn: "Send", args: []any{"GET", "https://u:p@foto.example/"}, end: "failed|0|the address is not valid||"},
		{name: "without a host", conn: open, fn: "Send", args: []any{"GET", "https:///x"}, end: "failed|0|the address is not valid||"},
		{name: "an invalid encoding", conn: open, fn: "Send", args: []any{"GET", "https://foto.example/a%zz"}, end: "failed|0|the address is not valid||"},
		{name: "a relative path of a connection with an address", conn: fixed, fn: "Send", args: []any{"GET", "/sitemap.xml"}, end: "ok|200||GET /api/sitemap.xml|", hits: 1},
		{name: "a forbidden header", conn: open, fn: "Header", args: []any{"{srv}/x", "Cookie", "a"}, end: "failed|0|the header Cookie is not allowed||", route: "*"},
		{name: "another header", conn: open, fn: "Header", args: []any{"{srv}/x", "X-A", "b"}, end: "ok|200||GET /x|", hits: 1, route: "*"},
		{name: "open and an address", conn: both, fn: "Send", args: []any{"GET", "{srv}/x"}, end: "failed|0|the connection is not available||"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			hits.Store(0)
			sink := &memSink{}
			var matched atomic.Int32
			r := newRig(t, rigConfig{
				url:     srv.URL,
				opts:    nethost.Options{AllowPrivateNetworks: true},
				streams: &fakeStreams{sinks: map[string]nethost.Sink{"sink": sink}, sources: map[string]nethost.Source{"source": textSource("abc", 3, "", "", nil)}},
				conn: func(c *nethost.Connection) {
					switch tt.conn {
					case fixed:
						if tt.fn == "Query" {
							c.BaseURL, _ = url.Parse(srv.URL + "/api?x=1")
						}
						return
					case open:
						c.BaseURL = nil
					}
					c.Open, c.Secrets = true, nil
					c.Match = func(method, path string) (string, bool) {
						matched.Add(1)
						return "*", true
					}
				},
			})
			args := make([]any, len(tt.args))
			for i, a := range tt.args {
				if s, ok := a.(string); ok {
					a = strings.ReplaceAll(s, "{srv}", srv.URL)
				}
				args[i] = a
			}
			r.send(tt.fn, args...)
			if got := r.end(); got != tt.end {
				t.Errorf("end: got %q, want %q", got, tt.end)
			}
			if hits.Load() != tt.hits {
				t.Errorf("hits: got %d, want %d", hits.Load(), tt.hits)
			}
			if obs := r.observed(); len(obs) != 1 || obs[0].Route != tt.route {
				t.Errorf("observations: %+v, want one with the route %q", obs, tt.route)
			}
			if tt.route == "" && matched.Load() != 0 {
				t.Error("match must not see this request")
			}
			if commits, _, content := sink.state(); (tt.fn == "Download" || tt.stored != "") && (commits != 1 || content != tt.stored) {
				t.Errorf("sink: %d commits, content %q, want %q", commits, content, tt.stored)
			}
		})
	}
}

// chain starts n servers, each of which redirects to the next with the status 302, while the last answers "end". It
// returns their addresses, their hits and the header Referer, which each has seen.
func chain(t *testing.T, n int, last http.HandlerFunc) (urls []string, hits []*atomic.Int32, referer func(i int) string) {
	t.Helper()
	urls = make([]string, n)
	hits = make([]*atomic.Int32, n)
	var mu sync.Mutex
	referers := make([]string, n)
	srvs := make([]*httptest.Server, n)
	for i := range n {
		hits[i] = &atomic.Int32{}
		srvs[i] = httptest.NewServer(countingHandler(hits[i], func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			referers[i] = r.Header.Get("Referer")
			mu.Unlock()
			if i == n-1 {
				last(w, r)
				return
			}
			http.Redirect(w, r, urls[i+1]+"/"+strconv.Itoa(i+1), http.StatusFound)
		}))
		t.Cleanup(srvs[i].Close)
		urls[i] = srvs[i].URL
	}
	return urls, hits, func(i int) string {
		mu.Lock()
		defer mu.Unlock()
		return referers[i]
	}
}

func openConn(c *nethost.Connection) {
	c.BaseURL, c.Open, c.Secrets = nil, true, nil
}

// TestOpenRedirects follows the redirects of an open connection to other servers, at most 4 times, next to the 5th.
func TestOpenRedirects(t *testing.T) {
	end := func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "end") }
	for _, tt := range []struct {
		name    string
		servers int
		end     string
		// reached is the number of servers, which got the request
		reached int
	}{
		{name: "four redirects over five servers", servers: 5, end: "ok|200||end|", reached: 5},
		{name: "the fifth redirect is the last answer", servers: 6, end: "rejected|302|HTTP 302: <a href=", reached: 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			urls, hits, referer := chain(t, tt.servers, end)
			r := newRig(t, rigConfig{url: urls[0], opts: nethost.Options{AllowPrivateNetworks: true}, conn: openConn})
			r.send("Send", "GET", urls[0]+"/0")
			if got := r.end(); !strings.HasPrefix(got, tt.end) {
				t.Errorf("end: got %q, want %q", got, tt.end)
			}
			for i, h := range hits {
				if want := int32(min(1, max(0, tt.reached-i))); h.Load() != want {
					t.Errorf("server %d: %d hits, want %d", i, h.Load(), want)
				}
				if got := referer(i); got != "" {
					t.Errorf("server %d has seen the referer %q", i, got)
				}
			}
			if obs := r.observed(); len(obs) != 1 {
				t.Errorf("a redirect is one observation: %+v", obs)
			}
		})
	}
}

// TestOpenRedirectTargets redirects an open connection once to each kind of target, next to a connection with an
// address, which shows that Go sets the header Referer and that the address of a connection is the limit.
func TestOpenRedirectTargets(t *testing.T) {
	var targetHits atomic.Int32
	var targetReferer atomic.Value
	target := httptest.NewServer(countingHandler(&targetHits, func(w http.ResponseWriter, r *http.Request) {
		targetReferer.Store(r.Header.Get("Referer"))
		fmt.Fprint(w, "target")
	}))
	t.Cleanup(target.Close)
	tu, _ := url.Parse(target.URL)
	for _, tt := range []struct {
		name    string
		open    bool
		to      string
		end     string
		class   nethost.Class
		hits    int32
		referer bool
	}{
		{name: "another server", open: true, to: target.URL + "/x", end: "ok|200||target|", class: nethost.Answered, hits: 1},
		{name: "ftp", open: true, to: "ftp://" + tu.Host + "/x", end: "rejected|302|", class: nethost.Answered},
		{name: "a user", open: true, to: "http://u:p@" + tu.Host + "/x", end: "rejected|302|", class: nethost.Answered},
		{name: "a forbidden address", open: true, to: "http://169.254.169.254/latest", end: "unknown|0|the connection was lost after the request was sent||", class: nethost.NotSent},
		{name: "another server of a connection with an address", open: false, to: target.URL + "/x", end: "rejected|302|", class: nethost.Answered},
		{name: "the same server of a connection with an address", open: false, to: "/api/same", end: "ok|200||same|", class: nethost.Answered, referer: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			targetHits.Store(0)
			targetReferer.Store("")
			var sameReferer atomic.Value
			sameReferer.Store("")
			mux := http.NewServeMux()
			mux.HandleFunc("/api/start", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, tt.to, http.StatusFound) })
			mux.HandleFunc("/api/same", func(w http.ResponseWriter, r *http.Request) {
				sameReferer.Store(r.Header.Get("Referer"))
				fmt.Fprint(w, "same")
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			cfg := rigConfig{url: srv.URL, opts: nethost.Options{AllowPrivateNetworks: true}}
			path := "/start"
			if tt.open {
				cfg.conn, path = openConn, srv.URL+"/api/start"
			}
			r := newRig(t, cfg)
			r.send("Send", "GET", path)
			if got := r.end(); !strings.HasPrefix(got, tt.end) {
				t.Errorf("end: got %q, want %q", got, tt.end)
			}
			if targetHits.Load() != tt.hits {
				t.Errorf("target: %d hits, want %d", targetHits.Load(), tt.hits)
			}
			if got := targetReferer.Load().(string); got != "" {
				t.Errorf("the other server has seen the referer %q", got)
			}
			if got := sameReferer.Load().(string); (got != "") != tt.referer {
				t.Errorf("referer on the same server: %q", got)
			}
			if obs := r.observed(); len(obs) != 1 || obs[0].Class != tt.class {
				t.Errorf("observations: %+v, want class %d", obs, tt.class)
			}
		})
	}
}

// TestOpenNetworks applies the release of the private networks to an open connection like to any other.
func TestOpenNetworks(t *testing.T) {
	for _, tt := range []struct {
		name  string
		allow bool
		end   string
		class nethost.Class
		hits  int32
	}{
		{name: "released", allow: true, end: "ok|200||hello|", class: nethost.Answered, hits: 1},
		{name: "not released", allow: false, end: "failed|0|the server can not be reached||", class: nethost.NotSent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(countingHandler(&hits, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				fmt.Fprint(w, "hello")
			}))
			t.Cleanup(srv.Close)
			r := newRig(t, rigConfig{url: srv.URL, opts: nethost.Options{AllowPrivateNetworks: tt.allow}, conn: openConn})
			r.send("Send", "GET", srv.URL+"/x")
			if got := r.end(); got != tt.end {
				t.Errorf("end: got %q, want %q", got, tt.end)
			}
			if hits.Load() != tt.hits {
				t.Errorf("hits: got %d, want %d", hits.Load(), tt.hits)
			}
			if obs := r.observed(); len(obs) != 1 || obs[0].Class != tt.class {
				t.Errorf("observations: %+v", obs)
			}
		})
	}
}

// TestOpenRedirectDropsOwnReferer shows that a header Referer, which the program has set itself, reaches the first
// server of an open connection, but not the server of its redirect, next to a connection with an address, whose
// redirect in its origin keeps it, because Go keeps such a header when it follows.
func TestOpenRedirectDropsOwnReferer(t *testing.T) {
	var atTarget atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atTarget.Store(r.Header.Get("Referer"))
		fmt.Fprint(w, "target")
	}))
	t.Cleanup(target.Close)
	for _, tt := range []struct {
		name string
		open bool
		// first and next are the header Referer at the first server and at the server of the redirect
		first, next string
	}{
		{name: "open, to another server", open: true, first: "own", next: ""},
		{name: "with an address, in its origin", open: false, first: "own", next: "own"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			atTarget.Store("")
			var atFirst, atEnd atomic.Value
			atFirst.Store("")
			atEnd.Store("")
			mux := http.NewServeMux()
			mux.HandleFunc("/api/start", func(w http.ResponseWriter, r *http.Request) {
				atFirst.Store(r.Header.Get("Referer"))
				to := "/api/end"
				if tt.open {
					to = target.URL + "/x"
				}
				http.Redirect(w, r, to, http.StatusFound)
			})
			mux.HandleFunc("/api/end", func(w http.ResponseWriter, r *http.Request) {
				atEnd.Store(r.Header.Get("Referer"))
				fmt.Fprint(w, "end")
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			cfg := rigConfig{url: srv.URL, opts: nethost.Options{AllowPrivateNetworks: true}}
			path := "/start"
			if tt.open {
				cfg.conn, path = openConn, srv.URL+"/api/start"
			}
			r := newRig(t, cfg)
			r.send("Header", path, "Referer", "own")
			if got := r.end(); !strings.HasPrefix(got, "ok|200|") {
				t.Fatalf("end: %q", got)
			}
			next := atEnd.Load().(string)
			if tt.open {
				next = atTarget.Load().(string)
			}
			if got := atFirst.Load().(string); got != tt.first {
				t.Errorf("first server: referer %q, want %q", got, tt.first)
			}
			if next != tt.next {
				t.Errorf("server of the redirect: referer %q, want %q", next, tt.next)
			}
		})
	}
}
