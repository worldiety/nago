// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package http

import (
	"mime"
	"net/http"
	"strings"
)

// IsolateContent sets the headers of a response, which delivers content of a user inline, e.g. an uploaded file for
// a preview, so that the content cannot run in the origin of the application:
//
//   - the media type, if not empty, and nosniff, so that the browser takes the media type as it is and never runs
//     the content as a script or a style sheet, which it is not declared as,
//   - a sandbox, so that the content, if someone opens its address as a page of its own, e.g. an SVG or an HTML file
//     in a new tab, runs without scripts and without the origin of the application. A PDF is left out, because
//     Chrome does not show a sandboxed PDF, and a PDF runs no script in the page anyway.
//
// It changes nothing, where a page of the application uses the content as an image, a video or by a fetch.
func IsolateContent(h http.Header, mediaType string) {
	if mediaType != "" {
		h.Set("Content-Type", mediaType)
	}

	h.Set("X-Content-Type-Options", "nosniff")

	if !isPDF(mediaType) {
		h.Set("Content-Security-Policy", "sandbox")
	}
}

// isPDF tells, whether the media type, e.g. "application/pdf; charset=binary", is the one of a PDF.
func isPDF(mediaType string) bool {
	mt, _, err := mime.ParseMediaType(mediaType)
	if err != nil {
		mt, _, _ = strings.Cut(mediaType, ";")
	}

	return strings.EqualFold(strings.TrimSpace(mt), "application/pdf")
}
