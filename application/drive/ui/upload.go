// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uidrive

import (
	"sync"
	"time"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/drive"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui/alert"
)

// uploadOptions returns, how files get into the directory. The id contains the directory, because the user may navigate
// to another one, while a dialog of the browser is open or while the files are on their way.
func (c TDrive) uploadOptions(wnd core.Window, uc drive.UseCases, dir drive.File) core.ImportFilesOptions {
	opts := c.importOptions
	opts.ID = c.current.ID() + "-upload-" + string(dir.ID)

	switch {
	case opts.OnSelect != nil:
		return opts

	case opts.OnCompletion != nil:
		onCompletion := opts.OnCompletion
		opts.OnCompletion = func(files []core.File) {
			onCompletion(files)
			for _, file := range files {
				putFile(wnd, uc, dir.ID, file)
			}
		}

		return opts

	default:
		changed := refresher(wnd, c.current)
		opts.OnSelect = func(files []core.SelectedFile) {
			uc.PutFiles(wnd.Subject(), dir.ID, files, drive.PutFilesOptions{
				PutOptions: drive.PutOptions{KeepVersion: true},
				Language:   wnd,
				OnChange:   changed,
			})
		}

		return opts
	}
}

func putFile(wnd core.Window, uc drive.UseCases, dir drive.FID, file core.File) {
	reader, err := file.Open()
	if err != nil {
		alert.ShowBannerError(wnd, err)
		return
	}
	defer reader.Close()

	if err := uc.Put(wnd.Subject(), dir, file.Name(), reader, drive.PutOptions{
		OriginalFilename: file.Name(),
		SourceHint:       drive.Upload,
		KeepVersion:      true,
	}); err != nil {
		alert.ShowBannerError(wnd, err)
		return
	}

	alert.ShowBannerMessage(wnd, alert.Message{
		Title:   StrUploadSuccessTitle.Get(wnd),
		Message: StrUploadSuccessX.Get(wnd, i18n.String("name", file.Name())),
		Intent:  alert.IntentOk,
	})
}

const (
	// refreshSoon is, after which time the first of many changes becomes visible.
	refreshSoon = 200 * time.Millisecond

	// refreshPause is the shortest time between two renderings, because that of a large directory is expensive.
	refreshPause = 2 * time.Second
)

// refresher returns a function, which renders the current directory soon, but not for each of many changes.
func refresher(wnd core.Window, current *core.State[drive.FID]) func() {
	var mutex sync.Mutex
	var next time.Time
	scheduled := false
	return func() {
		mutex.Lock()
		defer mutex.Unlock()

		if scheduled {
			return
		}

		scheduled = true
		wnd.PostDelayed(func() {
			mutex.Lock()
			defer mutex.Unlock()

			// whatever happens from now on, needs another rendering
			scheduled = false
			next = time.Now().Add(refreshPause)
			current.Invalidate()
		}, max(refreshSoon, time.Until(next)))
	}
}
