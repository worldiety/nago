// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"slices"
	"time"
)

const (
	// maxFormerImportAge is how long the imports of a superseded rendering are kept. The browser announces dropped files
	// at once, thus it only has to cover an interruption of the connection. After a minute, the window is gone anyway,
	// but the browser may need up to another half to try it again.
	maxFormerImportAge = 2 * time.Minute

	// maxFormerSources is how many superseded renderings are kept, because the functions of an import may hold
	// whatever its view has loaded.
	maxFormerSources = 50

	// maxFormerImports limits the imports of all superseded renderings, but the latest minFormerSources are always kept.
	maxFormerImports = 2000
	minFormerSources = 5
)

// importEntry are the options of an import and the source, which has offered it to the user.
type importEntry struct {
	*importSource
	options ImportFilesOptions
	// revision is unique within the scope and never zero, see [AcceptRevision].
	revision int64
}

// importSource is a rendering with its areas, or a dialog, which lets the user select files.
type importSource struct {
	owner  transferOwner // the login, for which the window has been rendered, see importOwner
	locale languageOf
	alive  func() bool // tells, whether the window still exists
}

// offeredImports are the imports of the same source.
type offeredImports struct {
	source       *importSource
	entries      []importEntry
	supersededAt time.Time
}

// imports are all imports of a window, for which the browser may still announce files. What the user sees now is always
// known, while everything else is forgotten after a while. A selection, which has been announced, has its own copy.
type imports struct {
	rendering offeredImports   // the current or the running one
	dialog    offeredImports   // the latest one, because the user can only answer one after another
	former    []offeredImports // superseded, the oldest first
}

// put adds the entry to the target, which is either the rendering or the dialog.
func (i *imports) put(target *offeredImports, newSource func() *importSource, options ImportFilesOptions, revision int64) {
	if target.source == nil {
		// only once for all areas of a rendering, because this reads the session
		target.source = newSource()
	}

	target.entries = append(target.entries, importEntry{importSource: target.source, options: options, revision: revision})
}

// supersede empties the target, because another rendering or dialog replaces it, but still remembers its entries.
func (i *imports) supersede(target *offeredImports, now time.Time) {
	if len(target.entries) > 0 {
		target.supersededAt = now
		i.former = append(i.former, *target)
	}

	*target = offeredImports{}
	i.prune(now)
}

// prune forgets the superseded imports, which are too old or too many.
func (i *imports) prune(now time.Time) {
	total := 0
	for _, f := range i.former {
		total += len(f.entries)
	}

	drop := 0
	for _, f := range i.former {
		left := len(i.former) - drop
		if now.Sub(f.supersededAt) <= maxFormerImportAge && left <= maxFormerSources && (total <= maxFormerImports || left <= minFormerSources) {
			break
		}

		total -= len(f.entries)
		drop++
	}

	i.former = slices.Delete(i.former, 0, drop) // also releases the functions
}

// find returns the import with the id and the revision, or the latest one of the id, if the revision is zero.
func (i *imports) find(id string, revision int64, now time.Time) (importEntry, bool) {
	i.prune(now)

	var found importEntry
	search := func(entries []importEntry) {
		for _, entry := range entries {
			if entry.options.ID == id && (revision == 0 || entry.revision == revision) && entry.revision > found.revision {
				found = entry
			}
		}
	}

	for _, f := range i.former {
		search(f.entries)
	}

	search(i.rendering.entries)
	search(i.dialog.entries)

	return found, found.revision != 0
}
