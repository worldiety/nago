// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package drive

import (
	"context"
	"io"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	"golang.org/x/text/language"
)

var (
	strBadName     = i18n.MustString("nago.drive.upload.bad_name", i18n.Values{language.English: "This name is not possible", language.German: "Dieser Name ist nicht möglich"})
	strBadNameDesc = i18n.MustVarString("nago.drive.upload.bad_name_desc", i18n.Values{language.English: "“{name}” contains one of the characters < > : \" \\ | ? * or is too long. Please rename it.", language.German: "„{name}“ enthält eines der Zeichen < > : \" \\ | ? * oder ist zu lang. Bitte benennen Sie es um."})
)

func newPutFiles(dirs *directories, put Put) PutFiles {
	return func(subject auth.Subject, parent FID, files []core.SelectedFile, opts PutFilesOptions) {
		if opts.PutOptions.SourceHint == Unknown {
			opts.PutOptions.SourceHint = Upload
		}

		if opts.Language == nil {
			opts.Language = subject
		}

		changed := opts.OnChange
		if changed == nil {
			changed = func() {}
		}

		folders := putFolders(dirs, subject, parent, files, opts)
		if len(folders) > 1 {
			changed()
		}

		byFolder := map[string][]core.SelectedFile{}
		for _, file := range files {
			if !file.Dir {
				byFolder[path.Dir(file.Path)] = append(byFolder[path.Dir(file.Path)], file)
			}
		}

		for name, files := range byFolder {
			folder := folders[name]
			known := map[string]File{}
			if folder.err == nil {
				known, folder.err = dirs.files(folder.fid)
			}

			for _, file := range files {
				if err := ValidateName(file.Name); err != nil && folder.err == nil {
					file.Reject(badName(opts.Language, file.Name, err))
					continue
				}

				if folder.err != nil {
					file.Reject(folder.err)
					continue
				}

				if existing, ok := known[file.Name]; ok && existing.CanRead(subject) && unchanged(existing, file) {
					file.Reject(nil)
					continue
				}

				putOpts := opts.PutOptions
				putOpts.OriginalFilename = file.Name
				putOpts.Modified = file.Modified

				// an error tells, that the user has canceled the file already
				_ = file.Receive(core.ReceiveStream(func(_ context.Context, r io.Reader) error {
					if err := put(subject, folder.fid, file.Name, r, putOpts); err != nil {
						return err
					}

					changed()
					return nil
				}), core.ReceiveOptions{})
			}
		}
	}
}

// putFolder is a directory of the selected files.
type putFolder struct {
	fid FID
	err error // why it could not be created
}

// putFolders creates all directories of the files. The keys are their paths, and that of the parent is ".".
func putFolders(dirs *directories, subject auth.Subject, parent FID, files []core.SelectedFile, opts PutFilesOptions) map[string]putFolder {
	// all paths by their depth, because a directory requires its parent
	var levels []map[string]struct{}
	for _, file := range files {
		folder := path.Dir(file.Path)
		if file.Dir {
			folder = file.Path
		}

		for ; folder != "."; folder = path.Dir(folder) {
			depth := strings.Count(folder, "/")
			for len(levels) <= depth {
				levels = append(levels, map[string]struct{}{})
			}

			levels[depth][folder] = struct{}{}
		}
	}

	folders := map[string]putFolder{".": {fid: parent}}
	for _, level := range levels {
		byParent := map[string][]string{}
		for _, folder := range slices.Sorted(maps.Keys(level)) {
			byParent[path.Dir(folder)] = append(byParent[path.Dir(folder)], path.Base(folder))
		}

		for parentPath, names := range byParent {
			parentFolder := folders[parentPath]
			if parentFolder.err != nil {
				for _, name := range names {
					folders[path.Join(parentPath, name)] = parentFolder
				}

				continue
			}

			for _, e := range dirs.mkdirs(subject, parentFolder.fid, names, opts.MkDirOptions) {
				folder := putFolder{fid: e.file.ID, err: e.err}
				if err := ValidateName(e.name); err != nil {
					folder.err = badName(opts.Language, e.name, err)
				}

				folders[path.Join(parentPath, e.name)] = folder
			}
		}
	}

	return folders
}

// files returns the entries of the directory by their name.
func (d *directories) files(fid FID) (map[string]File, error) {
	dir, err := d.load(fid)
	if err != nil {
		return nil, err
	}

	files, err := loadEntries(d.repo, dir.Entries.All())
	if err != nil {
		return nil, err
	}

	return filesByName(files), nil
}

// unchanged tells, whether the selected file is most likely the latest version of the existing one.
func unchanged(existing File, file core.SelectedFile) bool {
	if existing.FileInfo.IsNone() || file.Modified.IsZero() {
		return false
	}

	info := existing.FileInfo.Unwrap()
	return info.Size == file.Size && int64(info.Modified) == file.Modified.UnixMilli()
}

func badName(b i18n.Bundler, name string, cause error) error {
	return std.NewLocalizedError(strBadName.Get(b), strBadNameDesc.Get(b, i18n.String("name", name))).WithError(cause)
}
