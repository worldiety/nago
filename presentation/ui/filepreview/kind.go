// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package filepreview

import (
	"mime"
	"path/filepath"
	"strings"
)

// Kind tells how a file can be previewed.
type Kind int

const (
	// KindNone is a file without a preview, which can only be downloaded.
	KindNone Kind = iota
	// KindImage is a raster image or an SVG, which an image shows.
	KindImage
	// KindVideo is a video, which the video player shows.
	KindVideo
	// KindPDF is a PDF, which the PDF viewer shows.
	KindPDF
	// KindMarkdown is a markdown text, which is shown as rich text.
	KindMarkdown
	// KindText is any other UTF-8 text, which a read-only code editor shows.
	KindText
)

// KindOf classifies a file by its media type, e.g. "image/png" or "text/plain; charset=utf-8", and the extension of
// its name, if the media type is empty or too general.
func KindOf(name, mimeType string) Kind {
	mediaType := bareMediaType(mimeType)
	ext := strings.ToLower(filepath.Ext(name))

	switch mediaType {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/bmp", "image/svg+xml":
		return KindImage
	case "application/pdf":
		return KindPDF
	case "text/markdown", "text/x-markdown":
		return KindMarkdown
	}

	if strings.HasPrefix(mediaType, "video/") {
		return KindVideo
	}

	if strings.HasPrefix(mediaType, "image/") {
		return KindImage
	}

	switch ext {
	case ".md", ".markdown":
		return KindMarkdown
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
		if mediaType == "" || mediaType == "application/octet-stream" {
			return KindImage
		}
	case ".pdf":
		if mediaType == "" || mediaType == "application/octet-stream" {
			return KindPDF
		}
	}

	if isTextual(mediaType, ext) {
		return KindText
	}

	return KindNone
}

// bareMediaType returns the bare media type, e.g. "text/plain", of a possibly parameterized one, such as
// "text/plain; charset=utf-8", which the `file --mime` detection produces.
func bareMediaType(m string) string {
	if m == "" {
		return ""
	}
	if mt, _, err := mime.ParseMediaType(m); err == nil {
		return mt
	}
	// best-effort fallback: cut at the first ';'
	if idx := strings.IndexByte(m, ';'); idx >= 0 {
		return strings.TrimSpace(strings.ToLower(m[:idx]))
	}
	return strings.TrimSpace(strings.ToLower(m))
}

// isTextual reports whether the given media type / extension denotes a textual (utf8) format that can be shown
// in the read-only code editor.
func isTextual(mediaType, ext string) bool {
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}

	switch mediaType {
	case "application/json", "application/xml", "application/x-yaml", "application/yaml",
		"application/javascript", "application/x-sh", "application/x-shellscript",
		"application/toml", "application/x-toml":
		return true
	}

	// structured syntax suffixes, e.g. application/vnd.api+json
	if strings.HasSuffix(mediaType, "+json") || strings.HasSuffix(mediaType, "+xml") {
		return true
	}

	switch ext {
	case ".txt", ".md", ".markdown", ".json", ".xml", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg",
		".csv", ".tsv", ".log", ".go", ".js", ".ts", ".jsx", ".tsx", ".css", ".scss", ".html", ".htm",
		".sh", ".bash", ".zsh", ".py", ".rb", ".java", ".kt", ".c", ".h", ".cpp", ".hpp", ".rs", ".sql",
		".env", ".properties", ".gitignore", ".dockerfile", ".adoc", ".rst", ".tex":
		return true
	}

	return false
}

// languageForFilename maps a filename extension to a code editor language identifier (best effort).
func languageForFilename(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".go":
		return "go"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".ts", ".tsx":
		return "typescript"
	case ".json":
		return "json"
	case ".xml", ".svg":
		return "xml"
	case ".html", ".htm":
		return "html"
	case ".css", ".scss":
		return "css"
	case ".md", ".markdown":
		return "markdown"
	case ".yaml", ".yml":
		return "yaml"
	case ".sql":
		return "sql"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".py":
		return "python"
	default:
		return "text"
	}
}
