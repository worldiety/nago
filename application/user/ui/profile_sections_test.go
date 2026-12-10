// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uiuser_test

// Tests of the sections of the profile page (uiuser.ProfileSections, application.Configurator.AddProfileSections and
// SetProfileWidth) and of the helpers of the sections, which the account view and the profile page share. They use
// the world of the tests of the account view (account_sections_helpers_test.go).

import (
	"reflect"
	"slices"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/user"
	uiuser "go.wdy.de/nago/application/user/ui"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

const (
	pfRoute    = "account/profile"
	pfHeading  = "Mein Profil"
	pfPassword = "Passwort ändern"
	pfX        = uiuser.SectionID("test-profile-x")
	pfY        = uiuser.SectionID("test-profile-y")
)

var pfIDsKnown = []string{string(uiuser.SectionProfile), string(uiuser.SectionProfileActions), string(pfX), string(pfY)}

func pfSection(id uiuser.SectionID, title, entry string) uiuser.Section {
	return uiuser.Section{ID: id, Title: title, Entries: []uiuser.Entry{{ID: uiuser.EntryID(string(id) + "-entry"), View: ui.Text(entry)}}}
}

func pfEntry(id, text string) uiuser.Entry {
	return uiuser.Entry{ID: uiuser.EntryID(id), View: ui.Text(text)}
}

// pfOpen opens the profile page as s and returns its tree.
func (w *acWorld) pfOpen(t *testing.T, s user.Subject) proto.Component {
	t.Helper()
	win := w.app.Open(t, s, pfRoute)
	// the heading stands on the page and in the title of the window
	if n := win.FindAll(nagotest.Text(pfHeading)).Len(); n == 0 {
		t.Fatalf("no profile page: %s", acJoin(acTexts(win.Tree())))
	}

	return win.Tree()
}

func newPFWorld(t *testing.T, after func(cfg *application.Configurator)) (*acWorld, user.Subject) {
	t.Helper()
	w := newACWorld(t, nil, after)
	return w, w.person(t, "Pia", "Profil")
}

// TestProfileSections_Nago: without a registration, the profile page shows nago's sections in their order, with the
// change of the password in the actions. Counter row: no section of an application.
func TestProfileSections_Nago(t *testing.T) {
	w, pia := newPFWorld(t, nil)
	root := w.pfOpen(t, pia)
	if got := acIDs(root, pfIDsKnown...); !slices.Equal(got, []string{string(uiuser.SectionProfile), string(uiuser.SectionProfileActions)}) {
		t.Fatalf("sections: %q", got)
	}

	if !acTextWithin(root, pfPassword, string(uiuser.SectionProfileActions)) {
		t.Fatalf("%q is not in the actions: %s", pfPassword, acJoin(acTexts(root)))
	}
}

// TestProfileSections_Insert: an application inserts a section with a title after nago's first section, an entry at
// the beginning of the actions and one after the change of the password; two registrations run in their order, the
// second on the result of the first.
func TestProfileSections_Insert(t *testing.T) {
	w, pia := newPFWorld(t, func(cfg *application.Configurator) {
		cfg.AddProfileSections(func(wnd core.Window, sections []uiuser.Section) []uiuser.Section {
			sections = uiuser.InsertSection(sections, uiuser.SectionProfile, pfSection(pfX, "Abschnitt X", "Eintrag X"))
			sections = uiuser.InsertEntry(sections, uiuser.SectionProfileActions, "", pfEntry("test-first", "Erster Eintrag"))
			return uiuser.InsertEntry(sections, uiuser.SectionProfileActions, uiuser.EntryProfilePassword, pfEntry("test-last", "Letzter Eintrag"))
		})
		cfg.AddProfileSections(func(wnd core.Window, sections []uiuser.Section) []uiuser.Section {
			// after the same anchor: behind the section of the first registration
			return uiuser.InsertSection(sections, uiuser.SectionProfile, pfSection(pfY, "", "Eintrag Y ohne Titel"))
		})
	})

	root := w.pfOpen(t, pia)
	want := []string{string(uiuser.SectionProfile), string(pfX), string(pfY), string(uiuser.SectionProfileActions)}
	if got := acIDs(root, pfIDsKnown...); !slices.Equal(got, want) {
		t.Fatalf("sections: %q, want %q", got, want)
	}

	texts := acTexts(root)
	acOrder(t, "page", texts, "Abschnitt X", "Eintrag X", "Eintrag Y ohne Titel", "Erster Eintrag", pfPassword, "Letzter Eintrag")
	for _, c := range []struct{ text, id string }{
		{"Abschnitt X", string(pfX)},
		{"Eintrag X", string(pfX)},
		{"Eintrag Y ohne Titel", string(pfY)},
		{"Erster Eintrag", string(uiuser.SectionProfileActions)},
		{"Letzter Eintrag", string(uiuser.SectionProfileActions)},
	} {
		if !acTextWithin(root, c.text, c.id) {
			t.Errorf("%q is not in %s", c.text, c.id)
		}
	}
}

// TestProfileSections_Remove: an application removes the change of the password; the actions without entries are not
// shown. Counter row: the card of the profile stays.
func TestProfileSections_Remove(t *testing.T) {
	w, pia := newPFWorld(t, func(cfg *application.Configurator) {
		cfg.AddProfileSections(func(wnd core.Window, sections []uiuser.Section) []uiuser.Section {
			return uiuser.RemoveEntry(sections, uiuser.EntryProfilePassword)
		})
	})

	root := w.pfOpen(t, pia)
	acAbsent(t, "page", acTexts(root), pfPassword)
	if got := acIDs(root, pfIDsKnown...); !slices.Equal(got, []string{string(uiuser.SectionProfile)}) {
		t.Fatalf("sections: %q", got)
	}
}

// pfWidths returns the widths of the frames below root.
func pfWidths(root proto.Component) []string {
	var res []string
	for _, n := range acNodes(root) {
		v := reflect.Indirect(reflect.ValueOf(n.Component))
		if v.Kind() != reflect.Struct {
			continue
		}

		f := v.FieldByName("Frame")
		if !f.IsValid() || f.Kind() != reflect.Struct {
			continue
		}

		if w := f.FieldByName("Width"); w.IsValid() && w.String() != "" {
			res = append(res, w.String())
		}
	}

	return res
}

// TestProfileSections_Width: the page is ui.L560 wide, or as wide as SetProfileWidth says; the last call wins.
func TestProfileSections_Width(t *testing.T) {
	w, pia := newPFWorld(t, nil)
	if got := pfWidths(w.pfOpen(t, pia)); !slices.Contains(got, string(ui.L560)) {
		t.Fatalf("default width: %q", got)
	}

	w, pia = newPFWorld(t, func(cfg *application.Configurator) {
		cfg.SetProfileWidth(ui.L320)
		cfg.SetProfileWidth(ui.L880)
	})

	got := pfWidths(w.pfOpen(t, pia))
	if !slices.Contains(got, string(ui.L880)) || slices.Contains(got, string(ui.L560)) {
		t.Fatalf("width: %q", got)
	}
}

func ids(sections []uiuser.Section) []string {
	var res []string
	for _, s := range sections {
		res = append(res, string(s.ID))
		for _, e := range s.Entries {
			res = append(res, "  "+string(e.ID))
		}
	}

	return res
}

// TestInsertEntry: an entry goes after its anchor and after the entries, which others inserted after it, first
// without anchor, last with an unknown one; a missing section changes nothing; the input stays unchanged.
func TestInsertEntry(t *testing.T) {
	in := []uiuser.Section{
		{ID: "nago-a", Entries: []uiuser.Entry{{ID: "nago-a1"}, {ID: "nago-a2"}}},
		{ID: "nago-b", Entries: []uiuser.Entry{{ID: "nago-b1"}}},
	}

	before := ids(in)
	got := uiuser.InsertEntry(in, "nago-a", "nago-a1", uiuser.Entry{ID: "x"})
	got = uiuser.InsertEntry(got, "nago-a", "nago-a1", uiuser.Entry{ID: "y"})
	got = uiuser.InsertEntry(got, "nago-a", "", uiuser.Entry{ID: "first"})
	got = uiuser.InsertEntry(got, "nago-a", "unknown", uiuser.Entry{ID: "last"})
	got = uiuser.InsertEntry(got, "missing", "", uiuser.Entry{ID: "nowhere"})

	want := []string{"nago-a", "  first", "  nago-a1", "  x", "  y", "  nago-a2", "  last", "nago-b", "  nago-b1"}
	if !slices.Equal(ids(got), want) {
		t.Fatalf("got\n\t%q\nwant\n\t%q", ids(got), want)
	}

	if !slices.Equal(ids(in), before) {
		t.Fatalf("input changed: %q", ids(in))
	}
}

// TestInsertSection_NagoPrefix: a section goes after its anchor and after the sections, which others inserted, up to
// the next section of nago, i.e. one whose id begins with "nago-".
func TestInsertSection_NagoPrefix(t *testing.T) {
	in := []uiuser.Section{{ID: uiuser.SectionProfile}, {ID: uiuser.SectionProfileActions}}
	got := uiuser.InsertSection(in, uiuser.SectionProfile, uiuser.Section{ID: "x"})
	got = uiuser.InsertSection(got, uiuser.SectionProfile, uiuser.Section{ID: "y"})
	got = uiuser.InsertSection(got, "unknown", uiuser.Section{ID: "z"})
	want := []string{string(uiuser.SectionProfile), "x", "y", string(uiuser.SectionProfileActions), "z"}
	if !slices.Equal(ids(got), want) {
		t.Fatalf("got %q, want %q", ids(got), want)
	}
}
