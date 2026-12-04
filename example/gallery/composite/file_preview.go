// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"

	"go.wdy.de/nago/example/gallery/app"
	"go.wdy.de/nago/presentation/core"
	. "go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/filepreview"
)

func init() {
	app.Register("file-preview", func(wnd core.Window) core.View {
		files := []filepreview.File{
			memFile("gallery-chart", "chart.png", "image/png", chartPNG()),
			memFile("gallery-logo", "logo.svg", "image/svg+xml", []byte(logoSVG)),
			memFile("gallery-report", "report.pdf", "application/pdf", reportPDF()),
			memFile("gallery-numbers", "numbers.csv", "text/csv", []byte("month;sales\nJanuary;120\nFebruary;95\nMarch;140\n")),
		}

		var views []core.View
		for _, f := range files {
			views = append(views, filepreview.Thumbnail(wnd, f))
		}

		return HStack(views...).Gap(L8).Alignment(Center)
	})
}

// memFile is a file, whose content is in memory.
func memFile(id, name, mimeType string, data []byte) filepreview.File {
	return filepreview.File{
		ID:       id,
		Name:     name,
		MimeType: mimeType,
		Open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(data)), nil
		},
	}
}

const logoSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="160" viewBox="0 0 240 160">
<rect width="240" height="160" rx="20" fill="#2a9d8f"/>
<circle cx="80" cy="80" r="44" fill="#e9c46a"/>
<text x="140" y="92" font-size="36" fill="#ffffff" font-family="sans-serif">Logo</text>
</svg>`

// chartPNG draws a small bar chart.
func chartPNG() []byte {
	const w, h = 320, 200
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 0xf4, G: 0xf1, B: 0xea, A: 0xff}
	bar := color.RGBA{R: 0x26, G: 0x46, B: 0x53, A: 0xff}
	for y := range h {
		for x := range w {
			img.Set(x, y, bg)
		}
	}

	for i, value := range []int{120, 95, 140, 70, 160} {
		x0 := 30 + i*56
		for y := h - 20 - value; y < h-20; y++ {
			for x := x0; x < x0+36; x++ {
				img.Set(x, y, bar)
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// reportPDF writes a PDF with one page and a line of text.
func reportPDF() []byte {
	content := "BT /F1 28 Tf 72 700 Td (Quarterly report) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, obj := range objects {
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}

	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)

	return buf.Bytes()
}
