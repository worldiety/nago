// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uidrive

import (
	"fmt"
	"io"

	"go.wdy.de/nago/application/drive"
	drivehttp "go.wdy.de/nago/application/drive/http"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/filepreview"
)

// dialogPreview renders a full screen preview overlay for the file identified by previewFid, see
// [filepreview.Overlay]. Images, videos and PDFs are loaded from the authenticated drive endpoint, which supports
// range requests, so that a video can be wound.
func (c TDrive) dialogPreview(wnd core.Window, uc drive.UseCases, presented *core.State[bool], previewFid *core.State[drive.FID]) core.View {
	if !presented.Get() || previewFid.Get() == "" {
		return nil
	}

	fid := previewFid.Get()

	optFile, err := c.stat(fid)
	if err != nil {
		alert.ShowBannerError(wnd, err)
		return nil
	}
	if optFile.IsNone() {
		return nil
	}

	file := optFile.Unwrap()

	var mimeType string
	if !file.IsDir() && file.FileInfo.IsSome() {
		mimeType = file.FileInfo.Unwrap().MimeType
	}

	return filepreview.Overlay(wnd, presented, filepreview.File{
		ID:       string(file.ID),
		Name:     file.Filename,
		MimeType: mimeType,
		Open: func() (io.ReadCloser, error) {
			return openFile(wnd, uc, file.ID)
		},
		URI: core.URI(drivehttp.URL(file.ID)),
	})
}

// openFile opens the content of a drive file, with the permissions of the user of the window.
func openFile(wnd core.Window, uc drive.UseCases, fid drive.FID) (io.ReadCloser, error) {
	optFile, err := uc.Get(wnd.Subject(), fid, "")
	if err != nil {
		return nil, err
	}

	if optFile.IsNone() {
		return nil, fmt.Errorf("drive file %s: not found", fid)
	}

	return optFile.Unwrap().Open()
}
