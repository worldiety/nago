// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package drive

import (
	"iter"
	"slices"

	"go.wdy.de/nago/pkg/xstrings"
)

func applyStandardEntryOrder(repo Repository, seq iter.Seq[FID]) ([]FID, error) {
	files, err := loadEntries(repo, seq)
	if err != nil {
		return nil, err
	}

	return sortEntries(files), nil
}

// loadEntries returns the files of a directory. A stale reference is returned as a file, which only has an id, because
// we must not purge it.
func loadEntries(repo Repository, seq iter.Seq[FID]) ([]File, error) {
	var files []File
	for fid := range seq {
		optFile, err := readFileStat(repo, fid)
		if err != nil {
			return nil, err
		}

		if optFile.IsNone() {
			files = append(files, File{ID: fid})
			continue
		}

		files = append(files, optFile.Unwrap())
	}

	return files, nil
}

// stale tells, that there is only a reference to the file, see [loadEntries].
func (f File) stale() bool {
	return f.repo == nil
}

// sortEntries returns the ids in the order, in which a directory keeps them: the directories first and then by name.
func sortEntries(files []File) []FID {
	slices.SortFunc(files, func(a, b File) int {
		if a.IsDir() && !b.IsDir() {
			return -1
		}

		if b.IsDir() && !a.IsDir() {
			return 1
		}

		return xstrings.CompareIgnoreCase(a.Name(), b.Name())
	})

	fids := make([]FID, 0, len(files))
	for _, file := range files {
		fids = append(fids, file.ID)
	}

	return fids
}
