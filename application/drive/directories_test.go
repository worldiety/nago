// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package drive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/blob/mem"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/pkg/events"
)

// watchedRepo counts how often each file is saved and may refuse it.
type watchedRepo struct {
	Repository
	saves  sync.Map
	refuse atomic.Pointer[func(file File) error]
}

func (r *watchedRepo) Save(file File) error {
	n, _ := r.saves.LoadOrStore(file.ID, &atomic.Int64{})
	n.(*atomic.Int64).Add(1)
	if fn := r.refuse.Load(); fn != nil {
		if err := (*fn)(file); err != nil {
			return err
		}
	}

	return r.Repository.Save(file)
}

func (r *watchedRepo) count(fid FID) int64 {
	n, ok := r.saves.Load(fid)
	if !ok {
		return 0
	}

	return n.(*atomic.Int64).Load()
}

// testDrive is a drive in memory, whose lock can be held.
type testDrive struct {
	repo  *watchedRepo
	blobs blob.Store
	mutex sync.Mutex
	dirs  *directories
	put   Put
	mkdir MkDir
	root  FID
}

func newTestDrive(t *testing.T) *testDrive {
	t.Helper()

	d := &testDrive{
		repo:  &watchedRepo{Repository: json.NewSloppyJSONRepository[File, FID](mem.NewBlobStore(string(FileNamespace)))},
		blobs: mem.NewBlobStore("blobs"),
		root:  "root",
	}
	d.dirs = newDirectories(&d.mutex, events.NewEventBus(), d.repo, newTestRDB(t))
	d.put = newPut(d.dirs, d.blobs)
	d.mkdir = newMkDir(d.dirs)
	option.MustZero(d.repo.Repository.Save(File{ID: d.root, FileMode: os.ModeDir | 0700}))
	return d
}

func (d *testDrive) names(t *testing.T) []string {
	t.Helper()

	root := option.Must(readFileStat(d.repo, d.root)).Unwrap()
	var names []string
	for _, file := range option.Must(loadEntries(d.repo, root.Entries.All())) {
		names = append(names, file.Filename)
	}

	return names
}

// await returns, when n entries wait for the lock.
func (d *testDrive) await(t *testing.T, n int) {
	t.Helper()

	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		d.dirs.waitingMutex.Lock()
		waiting := len(d.dirs.waiting[d.root])
		d.dirs.waitingMutex.Unlock()
		if waiting == n {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("only %d are waiting", waiting)
		}
	}
}

func (d *testDrive) blobCount() int64 {
	return option.Must(blob.Count(context.Background(), d.blobs))
}

// Whatever has to wait for the lock, is entered into its directory at once.
func TestFilesAreEnteredTogether(t *testing.T) {
	d := newTestDrive(t)
	const count = 50

	d.mutex.Lock()
	var group sync.WaitGroup
	for i := range count {
		group.Go(func() {
			name := fmt.Sprintf("%02d.txt", count-i)
			if err := d.put(user.SU(), d.root, name, strings.NewReader(name), PutOptions{}); err != nil {
				t.Error(err)
			}
		})
		group.Go(func() {
			if _, err := d.mkdir(user.SU(), d.root, fmt.Sprintf("dir%02d", i%5), MkDirOptions{}); err != nil {
				t.Error(err)
			}
		})
	}

	d.await(t, 2*count)
	d.mutex.Unlock()
	group.Wait()

	if n := d.repo.count(d.root); n != 1 {
		t.Fatalf("the directory has been saved %d times", n)
	}

	names := d.names(t)
	if len(names) != count+5 || !slices.Equal(names[:6], []string{"dir00", "dir01", "dir02", "dir03", "dir04", "01.txt"}) || !slices.IsSorted(names[5:]) {
		t.Fatalf("unexpected order: %v", names)
	}

	root := option.Must(readFileStat(d.repo, d.root)).Unwrap()
	if root.AuditLog.Len() != count+5 {
		t.Fatalf("each entry must be logged, got %d", root.AuditLog.Len())
	}

	file := option.Must(root.EntryByName("07.txt")).Unwrap()
	if buf := option.Must(blob.Get(d.blobs, string(file.FileInfo.Unwrap().Blob))).Unwrap(); string(buf) != "07.txt" {
		t.Fatalf("unexpected content: %q", buf)
	}
}

// If the directory cannot be saved, nothing is left behind.
func TestFailedDirectoryLeavesNothing(t *testing.T) {
	d := newTestDrive(t)
	option.MustZero(d.put(user.SU(), d.root, "old.txt", strings.NewReader("old"), PutOptions{}))

	full := errors.New("disk is full")
	refuse := func(file File) error {
		if file.ID == d.root {
			return full
		}

		return nil
	}
	d.repo.refuse.Store(&refuse)
	if err := d.put(user.SU(), d.root, "new.txt", strings.NewReader("new"), PutOptions{}); !errors.Is(err, full) {
		t.Fatalf("unexpected error: %v", err)
	}

	// the directory does not change
	if err := d.put(user.SU(), d.root, "old.txt", strings.NewReader("newer"), PutOptions{}); err != nil {
		t.Fatal(err)
	}

	d.repo.refuse.Store(nil)
	if names := d.names(t); !slices.Equal(names, []string{"old.txt"}) {
		t.Fatalf("unexpected files: %v", names)
	}

	if n := option.Must(d.repo.Count()); n != 2 {
		t.Fatalf("expected the directory and its file, got %d files", n)
	}

	if n := d.blobCount(); n != 2 {
		t.Fatalf("expected the blobs of two versions, got %d", n)
	}
}

// A panic of one of them must neither block the others for ever nor the entire drive.
func TestPanicReleasesTheDirectory(t *testing.T) {
	d := newTestDrive(t)
	refuse := func(file File) error {
		if file.Filename == "evil" {
			panic("evil")
		}

		return nil
	}
	d.repo.refuse.Store(&refuse)

	func() {
		defer func() { _ = recover() }()
		_ = d.put(user.SU(), d.root, "evil", strings.NewReader("x"), PutOptions{})
	}()

	if err := d.put(user.SU(), d.root, "good", strings.NewReader("x"), PutOptions{}); err != nil {
		t.Fatal(err)
	}
}

// Nobody may believe that a file is stored, whose directory does not know it.
func TestPanicWithinABatch(t *testing.T) {
	d := newTestDrive(t)
	option.MustZero(d.put(user.SU(), d.root, "old", strings.NewReader("1"), PutOptions{}))
	refuse := func(file File) error {
		if file.Filename == "evil" {
			panic("evil")
		}

		return nil
	}
	d.repo.refuse.Store(&refuse)

	d.mutex.Lock()
	var group sync.WaitGroup
	files := []string{"old", "new", "new", "evil", "last"}
	errs := make([]error, len(files))
	for i, name := range files {
		group.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					errs[i] = fmt.Errorf("panic: %v", r)
				}
			}()

			errs[i] = d.put(user.SU(), d.root, name, strings.NewReader(fmt.Sprintf("content %d", i)), PutOptions{})
		})
		d.await(t, i+1)
	}

	d.mutex.Unlock()
	group.Wait()

	// The first one enters all. It panics, although its own file has got its version already.
	for i, name := range files {
		if errs[i] == nil {
			t.Errorf("%d: %s must fail", i, name)
		}
	}

	if names := d.names(t); !slices.Equal(names, []string{"old"}) {
		t.Fatalf("unexpected files: %v", names)
	}

	if n := option.Must(d.repo.Count()); n != 2 {
		t.Fatalf("expected the directory and its file, got %d files", n)
	}

	old := option.Must(option.Must(readFileStat(d.repo, d.root)).Unwrap().EntryByName("old")).Unwrap()
	if buf := option.Must(blob.Get(d.blobs, string(old.FileInfo.Unwrap().Blob))); buf.IsNone() || string(buf.Unwrap()) != "content 0" {
		t.Fatalf("the latest version has lost its content: %v", buf)
	}

	if n := d.blobCount(); n != 2 {
		t.Fatalf("expected the blobs of two versions, got %d", n)
	}
}

type unreadable struct{ t *testing.T }

func (u unreadable) Read([]byte) (int, error) {
	u.t.Error("nothing must be read")
	return 0, io.EOF
}

// The content may come from far away, so it is only read, if there is a chance to store it.
func TestPutChecksBeforeItReads(t *testing.T) {
	d := newTestDrive(t)
	file := option.Must(d.mkdir(user.SU(), d.root, "dir", MkDirOptions{}))
	stranger := fakeSubject{id: "stranger", rdb: newTestRDB(t)}

	for _, tc := range []struct {
		name   string
		err    error
		put    func() error
		denied bool
	}{
		{"name", os.ErrInvalid, func() error { return d.put(user.SU(), d.root, "a/b", unreadable{t}, PutOptions{}) }, false},
		{"permission", nil, func() error { return d.put(stranger, d.root, "a", unreadable{t}, PutOptions{}) }, true},
		{"parent", os.ErrNotExist, func() error { return d.put(user.SU(), "gone", "a", unreadable{t}, PutOptions{}) }, false},
	} {
		if err := tc.put(); tc.denied && !permission.IsDenied(err) || tc.err != nil && !errors.Is(err, tc.err) {
			t.Errorf("%s: unexpected error: %v", tc.name, err)
		}
	}

	if err := d.put(user.SU(), d.root, "dir", strings.NewReader("x"), PutOptions{}); !errors.Is(err, os.ErrExist) {
		t.Errorf("a directory must not become a file, got %v", err)
	}

	if got := option.Must(readFileStat(d.repo, file.ID)).Unwrap(); !got.IsDir() || got.FileInfo.IsSome() {
		t.Errorf("the directory has changed: %+v", got)
	}

	if n := d.blobCount(); n != 0 {
		t.Errorf("there must not be any blob, got %d", n)
	}
}

// A store in the cloud has no local file, which the tool of the system could look at.
func TestMimeTypeWithoutALocalFile(t *testing.T) {
	d := newTestDrive(t)
	for name, tc := range map[string]struct {
		content string
		want    string
	}{
		"a.png":     {"\x89PNG\r\n\x1a\n" + strings.Repeat("x", 1000), "image/png"},
		"renamed":   {"%PDF-1.7", "application/pdf"},
		"a.CSS":     {"a { color: red }", "text/css"},
		"a.txt":     {"hello", "text/plain"},
		"a.unknown": {"\x00\x01", "application/octet-stream"},
		"empty":     {"", "text/plain"},
	} {
		src := io.Reader(strings.NewReader(tc.content))
		if len(tc.content) > 10 {
			// the first bytes arrive one after another
			src = io.MultiReader(bytes.NewReader([]byte(tc.content[:3])), strings.NewReader(tc.content[3:]))
		}

		option.MustZero(d.put(user.SU(), d.root, name, src, PutOptions{}))
		root := option.Must(readFileStat(d.repo, d.root)).Unwrap()
		if got := option.Must(root.EntryByName(name)).Unwrap().FileInfo.Unwrap().MimeType; got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
}

// A single process looks at many files, and each of them gets its own media type.
func TestFileToolAnswersEachQuestion(t *testing.T) {
	if _, err := exec.LookPath("file"); err != nil {
		t.Skip("the tool is not installed")
	}

	dir := t.TempDir()
	var group sync.WaitGroup
	for i := range 3 * maxFilesPerProcess {
		group.Go(func() {
			name, content, want := filepath.Join(dir, fmt.Sprintf("%d: a", i)), "hello", "text/plain"
			switch i % 3 {
			case 1:
				content, want = "%PDF-1.7\n", "application/pdf"
			case 2:
				if got, err := systemTool.ask(name + " missing"); err == nil {
					t.Errorf("a missing file has no type, but got %q", got)
				}
			}

			option.MustZero(os.WriteFile(name, []byte(content), 0600))
			if got, err := systemTool.ask(name); err != nil || got != want {
				t.Errorf("%s: got %q, want %q: %v", name, got, want, err)
			}
		})
	}

	group.Wait()
}

func TestParseFileOutput(t *testing.T) {
	const out = `/a/ls:                                 application/x-mach-binary; charset=binary
/a/ls (for architecture x86_64):	application/x-mach-binary; charset=binary
/b: 1:                                 image/png; charset=binary
/c:                                    cannot open '/c' (No such file or directory)
`
	got := parseFileOutput(out, []*fileQuestion{{fname: "/a/ls"}, {fname: "/b: 1"}, {fname: "/c"}, {fname: "/d"}})
	want := map[string]string{"/a/ls": "application/x-mach-binary", "/b: 1": "image/png"}
	if !maps.Equal(got, want) {
		t.Fatalf("unexpected types: %v", got)
	}
}
