// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nethost

import (
	"net/url"
	"strings"

	"go.wdy.de/nago/pkg/gostrict/std/dict"
)

// validBase tells, whether the address of a connection, which is not open, has a host and http or https.
func validBase(u *url.URL) bool {
	return u != nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
}

// OpenAddress returns the address, to which an open connection sends a request of the path, see [Connection.Open], or
// false, if the path is no absolute address with http or https, a host and no user. The address is sent as it is
// written: an encoding with % stays, each byte, which an address must encode, e.g. a space or a letter beyond ASCII,
// is encoded, and a fragment is dropped. The query of a request comes behind the query of the address. A host may use
// it to treat a request like an open connection does, e.g. to count it, although it was refused before.
func OpenAddress(path string) (*url.URL, bool) {
	for i := 0; i < len(path); i++ {
		if c := path[i]; c < 0x20 || c == 0x7f {
			return nil, false
		}
	}
	raw, _, _ := strings.Cut(path, "#")
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return nil, false
	}
	// the authority stays as it is written, so that url.Parse refuses what is no host
	end := strings.IndexAny(rest, "/?")
	if end < 0 {
		end = len(rest)
	}
	tail, ok := encodeTail(rest[end:])
	if !ok {
		return nil, false
	}
	u, err := url.Parse(scheme + "://" + rest[:end] + tail)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, false
	}
	return u, true
}

// encodeTail encodes each byte of the path and of the query, which an address must encode, and keeps what is already
// encoded with %; false means a % without two hexadecimal digits. What it keeps is what url.URL keeps in RawPath, so
// that the address is sent as it is written.
func encodeTail(s string) (string, bool) {
	const digits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '%':
			if i+2 >= len(s) || !isHex(s[i+1]) || !isHex(s[i+2]) {
				return "", false
			}
			b.WriteByte(c)
		case keptInAddress(c):
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(digits[c>>4])
			b.WriteByte(digits[c&15])
		}
	}
	return b.String(), true
}

// keptInAddress tells, whether the byte stands in the path or the query without an encoding: the unreserved
// characters, the delimiters of RFC 3986 and the brackets, which browsers leave alone, too.
func keptInAddress(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	}
	return strings.IndexByte("-._~!$&'()*+,;=:@/?[]", c) >= 0
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// appendQuery adds the parameters of a request, encoded and in the order of their keys, behind the query of an
// address as it is written, also if a key is already there.
func appendQuery(raw string, query dict.Map[string, string]) string {
	values := url.Values{}
	for k, v := range query.All() {
		values.Set(k, v)
	}
	encoded := values.Encode()
	switch {
	case encoded == "":
		return raw
	case raw == "" || strings.HasSuffix(raw, "&"):
		return raw + encoded
	}
	return raw + "&" + encoded
}
