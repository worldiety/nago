// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uiuser

import (
	"strings"

	"go.wdy.de/nago/presentation/core"
)

// SectionID identifies a section of the account view or of the profile page, EntryID an entry of a section. The ids,
// which begin with "nago-", are nago's; an application chooses other ones.
type SectionID string
type EntryID string

// nagoPrefix begins the ids of nago's sections and entries.
const nagoPrefix = "nago-"

// Section is a section of the account view (AccountSections) or of the profile page (ProfileSections) as data. The
// ID becomes the id of the rendered section. A section without entries is not shown.
type Section struct {
	ID      SectionID
	Title   string
	Entries []Entry
}

// Entry is an entry of a section: any view, e.g. an AccountAction in the account view or a list.Entry in the actions
// of the profile page.
type Entry struct {
	ID   EntryID
	View core.View
}

// InsertSection returns sections with s after the section after and after the sections which follow it up to the next
// of nago's sections, so that several sections inserted after the same anchor keep the order of insertion. If there
// is no such section, s comes last.
func InsertSection(sections []Section, after SectionID, s Section) []Section {
	at := len(sections)
	for i, section := range sections {
		if section.ID != after {
			continue
		}

		at = i + 1
		for at < len(sections) && !strings.HasPrefix(string(sections[at].ID), nagoPrefix) {
			at++
		}

		break
	}

	// a new slice, the caller may still hold sections
	res := make([]Section, 0, len(sections)+1)
	res = append(res, sections[:at]...)
	res = append(res, s)
	res = append(res, sections[at:]...)
	return res
}

// InsertEntry returns sections with e in the section in: after the entry after and after the entries which follow it
// up to the next of nago's entries, so that several entries inserted after the same anchor keep the order of
// insertion. An empty after puts e first; an after, which the section does not hold, puts e last. Without the
// section in, sections stay as they are.
func InsertEntry(sections []Section, in SectionID, after EntryID, e Entry) []Section {
	// new slices, the caller may still hold sections and their entries
	res := make([]Section, 0, len(sections))
	for _, section := range sections {
		if section.ID != in {
			res = append(res, section)
			continue
		}

		at := 0
		if after != "" {
			at = len(section.Entries)
			for i, entry := range section.Entries {
				if entry.ID != after {
					continue
				}

				at = i + 1
				for at < len(section.Entries) && !strings.HasPrefix(string(section.Entries[at].ID), nagoPrefix) {
					at++
				}

				break
			}
		}

		entries := make([]Entry, 0, len(section.Entries)+1)
		entries = append(entries, section.Entries[:at]...)
		entries = append(entries, e)
		entries = append(entries, section.Entries[at:]...)
		section.Entries = entries
		res = append(res, section)
	}

	return res
}

// RemoveEntry returns sections without the entry id; a section left without entries is not shown.
func RemoveEntry(sections []Section, id EntryID) []Section {
	// new slices, the caller may still hold sections and their entries
	res := make([]Section, 0, len(sections))
	for _, section := range sections {
		entries := make([]Entry, 0, len(section.Entries))
		for _, entry := range section.Entries {
			if entry.ID != id {
				entries = append(entries, entry)
			}
		}

		section.Entries = entries
		res = append(res, section)
	}

	return res
}
