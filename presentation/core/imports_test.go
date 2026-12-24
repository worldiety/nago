// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"fmt"
	"testing"
	"time"
)

// importTest renders areas without a window. The revisions count from 1.
type importTest struct {
	imports
	now      time.Time
	revision int64
	sources  int
}

func (i *importTest) source() *importSource {
	i.sources++
	return &importSource{}
}

// render replaces all areas and returns the revision of the first one.
func (i *importTest) render(ids ...string) int64 {
	i.supersede(&i.rendering, i.now)
	first := i.revision + 1
	for _, id := range ids {
		i.revision++
		i.put(&i.rendering, i.source, ImportFilesOptions{ID: id}, i.revision)
	}

	return first
}

func (i *importTest) open(id string) int64 {
	i.supersede(&i.dialog, i.now)
	i.revision++
	i.put(&i.dialog, i.source, ImportFilesOptions{ID: id}, i.revision)
	return i.revision
}

func (i *importTest) expect(t *testing.T, id string, revision, want int64) {
	t.Helper()

	entry, ok := i.find(id, revision, i.now)
	if ok != (want != 0) || entry.revision != want || ok && entry.options.ID != id {
		t.Fatalf("import %q with revision %d: want %d, got %d of %q", id, revision, want, entry.revision, entry.options.ID)
	}
}

func areas(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("area %d", i)
	}

	return ids
}

func TestImportsKnowEachRevision(t *testing.T) {
	i := &importTest{now: time.Now()}
	first := i.render("a", "b")
	second := i.render("a", "a")
	dialog := i.open("a")

	i.expect(t, "a", first, first)
	i.expect(t, "b", first+1, first+1)
	i.expect(t, "a", second, second)
	i.expect(t, "a", second+1, second+1)
	i.expect(t, "a", dialog, dialog)

	i.expect(t, "b", first, 0)
	i.expect(t, "a", dialog+1, 0)
	i.expect(t, "c", 0, 0)

	i.expect(t, "a", 0, dialog)
	i.expect(t, "b", 0, first+1)
	i.expect(t, "a", 0, dialog)
	third := i.render("a")
	i.expect(t, "a", 0, third)
}

// Each source reads the session, which would be expensive for each of many areas.
func TestImportsDescribeTheirWindowOncePerRendering(t *testing.T) {
	i := &importTest{now: time.Now()}
	i.render()
	if i.sources != 0 {
		t.Fatal("a rendering without an area needs no source")
	}

	i.render(areas(255)...)
	i.render(areas(255)...)
	i.open("a")
	if i.sources != 3 {
		t.Fatalf("want 3 sources, got %d", i.sources)
	}
}

func TestImportsForgetWhatIsNotVisibleAnymore(t *testing.T) {
	i := &importTest{now: time.Now()}
	dialog := i.open("dialog")
	first := i.render("a")
	second := i.render("a", "b")

	// what the user sees is never forgotten
	i.now = i.now.Add(24 * time.Hour)
	i.expect(t, "dialog", dialog, dialog)
	i.expect(t, "a", first, 0)
	i.expect(t, "a", second, second)

	i.render()
	i.now = i.now.Add(maxFormerImportAge)
	i.expect(t, "a", second, second)
	i.expect(t, "b", 0, second+1)
	i.now = i.now.Add(1)
	i.prune(i.now)
	if len(i.former) != 0 {
		t.Fatalf("%d former renderings are still known", len(i.former))
	}

	i.expect(t, "b", 0, 0)
	i.expect(t, "dialog", dialog, dialog)
}

func TestImportsAreLimited(t *testing.T) {
	for _, test := range []struct{ areas, former int }{
		{1, maxFormerSources},
		{maxFormerImports / maxFormerSources, maxFormerSources},
		{255, maxFormerImports / 255},
		{maxFormerImports, minFormerSources},
	} {
		t.Run(fmt.Sprint(test.areas), func(t *testing.T) {
			i := &importTest{now: time.Now()}
			dialog := i.open("dialog")
			ids := areas(test.areas)
			var revisions []int64
			for range 2 * maxFormerSources {
				revisions = append(revisions, i.render(ids...))
			}

			if len(i.former) != test.former {
				t.Fatalf("want %d former renderings, got %d", test.former, len(i.former))
			}

			for _, f := range i.former[len(i.former):cap(i.former)] {
				if f.entries != nil {
					t.Fatal("a forgotten rendering still holds its functions")
				}
			}

			current := len(revisions) - 1
			i.expect(t, ids[0], revisions[current], revisions[current])
			i.expect(t, ids[0], revisions[current-test.former], revisions[current-test.former])
			i.expect(t, ids[0], revisions[current-test.former-1], 0)
			i.expect(t, "dialog", dialog, dialog)
		})
	}
}
