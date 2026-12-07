// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgai

// Acceptance tests of the heads of the sessions through the real wiring (wokoda R-DEC-ASSISTANT-SESSION-HEADS,
// requirements/dec/R-DEC-ASSISTANT-SESSION-HEADS/detail.md, „Rücksicherung“): a Configurator with Enable keeps the
// heads in nago.ai.session.head. A backup copies the database with the conversations and their heads at one moment,
// like a crash, and a restore replaces the data at the next start. Afterwards, every search equals reading every
// session and the heads are those of the restored conversations, none of the former ones. A crash while the start
// replaces the data is covered by the tests of application/backup.

import (
	"bytes"
	"context"
	stdjson "encoding/json"
	"io"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/pkg/xtime"
	"go.wdy.de/nago/presentation/core"
)

const headStoreName = "nago.ai.session.head"

// headsPatience bounds every wait for a result; only a result which never comes ends the wait.
const headsPatience = 10 * time.Second

// headsPerson is a signed in user who may read every session, like an administrator, with an id of its own.
type headsPerson struct {
	user.Subject
	id user.ID
}

func (p headsPerson) ID() user.ID { return p.id }

func as(id user.ID) auth.Subject { return headsPerson{Subject: user.SU(), id: id} }

// headsApp is a Configurator with the AI management on a data directory, the store of the conversations and use
// cases without Heads on it, which read every session: the reference.
type headsApp struct {
	t       *testing.T
	cfg     *application.Configurator
	app     *core.Application
	mgmt    Management
	content blob.Store
	ref     session.UseCases
	once    sync.Once
}

func openHeadsApp(t *testing.T, dir string) *headsApp {
	t.Helper()
	cfg := application.NewConfigurator()
	cfg.SetDataDir(dir)
	cfg.SetApplicationID("de.worldiety.ai.headstest")
	mgmt, err := Enable(cfg)
	if err != nil {
		t.Fatal(err)
	}
	app, err := cfg.NewInProcessApplication()
	if err != nil {
		t.Fatal(err)
	}
	a := &headsApp{t: t, cfg: cfg, app: app, mgmt: mgmt}
	t.Cleanup(a.close)
	if a.content, err = cfg.EntityStore(string(session.Namespace)); err != nil {
		t.Fatal(err)
	}
	rdb, err := cfg.RDB()
	if err != nil {
		t.Fatal(err)
	}
	a.ref = session.NewUseCases(session.Repository(json.NewSloppyJSONRepository[session.Session, session.ID](a.content)), rdb)
	return a
}

func (a *headsApp) close() { a.once.Do(a.app.Destroy) }

// heads returns the store of the heads, which the AI management opened; it fails the test if there is none.
func (a *headsApp) heads() blob.Store {
	a.t.Helper()
	stores, err := a.cfg.Stores()
	if err != nil {
		a.t.Fatal(err)
	}
	o, err := stores.Get(headStoreName)
	if err != nil {
		a.t.Fatal(err)
	}
	if o.IsNone() {
		a.t.Fatalf("the AI management keeps no heads in %s", headStoreName)
	}
	return o.Unwrap()
}

// restore unpacks the backup and confirms it; the next start replaces the data, see reopen.
func (a *headsApp) restore(zipped []byte) {
	a.t.Helper()
	bm, err := a.cfg.BackupManagement()
	if err != nil {
		a.t.Fatal(err)
	}

	if _, err := bm.UseCases.Restore(context.Background(), user.SU(), bytes.NewReader(zipped)); err != nil {
		a.t.Fatal(err)
	}

	if err := bm.UseCases.ApplyRestore(user.SU()); err != nil {
		a.t.Fatal(err)
	}
}

// backup returns a backup of the application.
func (a *headsApp) backup() []byte {
	a.t.Helper()
	bm, err := a.cfg.BackupManagement()
	if err != nil {
		a.t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := bm.UseCases.Backup(context.Background(), user.SU(), &buf); err != nil {
		a.t.Fatal(err)
	}

	return buf.Bytes()
}

// all reads every session, children included.
func (a *headsApp) all() []session.Session {
	a.t.Helper()
	var res []session.Session
	for s, err := range a.ref.FindAll(user.SU(), session.FindAllOptions{IncludeChildren: true}) {
		if err == nil {
			res = append(res, s)
		}
	}
	return res
}

// headKey is the key of the head of s, as the decision names it.
func headKey(s session.Session) string {
	switch {
	case s.ParentID != "":
		return "k/" + string(s.ParentID) + "/" + string(s.ID)
	case s.Pending != nil:
		return "h/" + string(s.CreatedBy) + "/w/" + string(s.ID)
	default:
		return "h/" + string(s.CreatedBy) + "/n/" + string(s.ID)
	}
}

func headKeys(t *testing.T, store blob.Store) []string {
	t.Helper()
	var res []string
	for _, prefix := range []string{"h/", "k/"} {
		for k, err := range store.List(context.Background(), blob.ListOptions{Prefix: prefix}) {
			if err != nil {
				t.Fatal(err)
			}
			res = append(res, k)
		}
	}
	slices.Sort(res)
	return res
}

// wantHeads are the heads of the conversations in the store, one for each, none else.
func (a *headsApp) wantHeads() []string {
	var res []string
	for _, s := range a.all() {
		res = append(res, headKey(s))
	}
	slices.Sort(res)
	return res
}

// awaitHeads waits until the heads are those of the conversations: the build after a restore has finished.
func (a *headsApp) awaitHeads(what string) {
	a.t.Helper()
	heads := a.heads()
	deadline := time.Now().Add(headsPatience)
	for {
		got, want := headKeys(a.t, heads), a.wantHeads()
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(deadline) {
			a.t.Fatalf("%s: the heads are\n\t%q\nnot those of the conversations\n\t%q", what, got, want)
		}
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
}

var (
	headsCtxA     = session.FindResumableOptions{Tags: []string{"ctx:a"}, ProviderHint: "p"}
	headsCtxOther = session.FindResumableOptions{Tags: []string{"ctx:a"}, ProviderHint: "q"}
)

// readingAll is the reference of FindResumable: the newest waiting session without parent of the subject in the
// context, found by reading every session, the first in the order of the store among equally new ones.
func readingAll(ref session.UseCases, subject auth.Subject, opts session.FindResumableOptions) session.ID {
	var best *session.Session
	for s, err := range ref.FindAll(subject, session.FindAllOptions{}) {
		if err != nil || s.Pending == nil || s.ParentID != "" || s.CreatedBy != subject.ID() || s.ProviderHint != opts.ProviderHint || len(s.Tags) != len(opts.Tags) {
			continue
		}
		if !slices.ContainsFunc(opts.Tags, func(t string) bool { return !slices.Contains(s.Tags, t) }) && (best == nil || s.UpdatedAt > best.UpdatedAt) {
			best = &s
		}
	}
	if best == nil {
		return ""
	}
	return best.ID
}

func idsOfAll(uc session.UseCases, subject auth.Subject, opts session.FindAllOptions) []session.ID {
	var res []session.ID
	for s, err := range uc.FindAll(subject, opts) {
		if err == nil {
			res = append(res, s.ID)
		}
	}
	return res
}

// same fails the test where a search of the AI management differs from reading every session, for every creator
// of a session in the store and alice and bob.
func (a *headsApp) same(step string) {
	a.t.Helper()
	ids := []user.ID{"alice", "bob"}
	for _, s := range a.all() {
		if !slices.Contains(ids, s.CreatedBy) {
			ids = append(ids, s.CreatedBy)
		}
	}
	uc := a.mgmt.SessionUseCases
	for _, id := range ids {
		p := as(id)
		for _, c := range []session.FindResumableOptions{headsCtxA, headsCtxOther} {
			found, err := uc.FindResumable(p, c)
			if err != nil {
				a.t.Errorf("%s: %s: FindResumable: %v", step, id, err)
				continue
			}
			got := session.ID("")
			if found.IsSome() {
				got = found.Unwrap().ID
			}
			if want := readingAll(a.ref, p, c); got != want {
				a.t.Errorf("%s: %s continues %q in %v, reading every session %q", step, id, got, c, want)
			}
		}
		for _, opts := range []session.FindAllOptions{{CreatedBy: id}, {CreatedBy: id, Tags: headsCtxA.Tags}} {
			if got, want := idsOfAll(uc, p, opts), idsOfAll(a.ref, p, opts); !slices.Equal(got, want) {
				a.t.Errorf("%s: FindAll %+v: %q, reading every session %q", step, opts, got, want)
			}
		}
	}
}

func waitingSession(id session.ID, by user.ID, updated int, parent session.ID) session.Session {
	s := plainSession(id, by, updated, parent)
	call := completion.ToolCall{ID: "q1", Name: completion.AskUserToolName, Arguments: stdjson.RawMessage(`{"question":"which?"}`)}
	s.Messages = append(s.Messages, completion.Message{Role: completion.Assistant, Content: []completion.Content{call}})
	s.Pending = &completion.Continuation{Pending: []completion.PendingCall{{Kind: completion.PendingQuestion, Call: call}}}
	s.PendingRevision = 1
	return s
}

func plainSession(id session.ID, by user.ID, updated int, parent session.ID) session.Session {
	return session.Session{ID: id, Model: "fake-model", CreatedBy: by, ParentID: parent, ProviderHint: headsCtxA.ProviderHint, Tags: headsCtxA.Tags,
		CreatedAt: xtime.UnixMilliseconds(updated), UpdatedAt: xtime.UnixMilliseconds(updated),
		Messages: []completion.Message{{Role: completion.User, Content: []completion.Content{completion.Text{Text: "question " + string(id)}}}}}
}

// seed writes the sessions into the store of the conversations of the data directory, without the AI management,
// thus without heads, like a former version. The next start of the AI management builds their heads.
func seed(t *testing.T, dir string, sessions ...session.Session) {
	t.Helper()
	cfg := application.NewConfigurator()
	cfg.SetDataDir(dir)
	cfg.SetApplicationID("de.worldiety.ai.headstest")
	store, err := cfg.EntityStore(string(session.Namespace))
	if err != nil {
		t.Fatal(err)
	}

	repo := session.Repository(json.NewSloppyJSONRepository[session.Session, session.ID](store))
	for _, s := range sessions {
		if err := repo.Save(s); err != nil {
			t.Fatal(err)
		}
	}

	stores, err := cfg.Stores()
	if err != nil {
		t.Fatal(err)
	}

	if err := stores.(io.Closer).Close(); err != nil {
		t.Fatal(err)
	}
}

// oldSessions writes conversations of alice and bob through the AI management.
func (a *headsApp) oldSessions() {
	a.t.Helper()
	for _, by := range []user.ID{"alice", "alice", "bob"} {
		if _, err := a.mgmt.SessionUseCases.Create(as(by), session.CreateOptions{Model: "fake-model", Tags: headsCtxA.Tags, ProviderHint: headsCtxA.ProviderHint, Input: []completion.Content{completion.Text{Text: "old"}}}); err != nil {
			a.t.Fatal(err)
		}
	}
}

// restoredSessions are the conversations of a backup: waiting ones of alice and bob, an answered one of alice with a
// child which bob created by continuing it.
func restoredSessions() []session.Session {
	return []session.Session{
		waitingSession("n1", "alice", 1_000, ""),
		plainSession("n2", "alice", 1_001, ""),
		waitingSession("n3", "bob", 1_002, ""),
		plainSession("n4", "bob", 1_003, "n2"),
	}
}

func ids(sessions []session.Session) []session.ID {
	var res []session.ID
	for _, s := range sessions {
		res = append(res, s.ID)
	}

	slices.Sort(res)
	return res
}

// TestHeads_RestoreKeepsTheHeads (R-DEC-ASSISTANT-SESSION-HEADS, row „Rücksicherung gelungen“): after a restore of a
// backup, whose heads have been built, every search equals reading every session, and the heads are those of the
// restored conversations: none is left of the former ones. Counter row: before the restore, the heads are those of the
// former conversations, which the searches find.
func TestHeads_RestoreKeepsTheHeads(t *testing.T) {
	srcDir := t.TempDir()
	seed(t, srcDir, restoredSessions()...)
	src := openHeadsApp(t, srcDir)
	src.awaitHeads("the heads of the backup")
	zipped := src.backup()
	src.close()

	dir := t.TempDir()
	a := openHeadsApp(t, dir)
	a.oldSessions()
	a.awaitHeads("counter row: before the restore")
	a.same("counter row: before the restore")
	former := ids(a.all())
	a.restore(zipped)
	if got := ids(a.all()); !slices.Equal(got, former) {
		t.Fatalf("premise: the restore changed the data before the start: %q", got)
	}

	// the start replaces the data
	a.close()
	a = openHeadsApp(t, dir)
	if got, want := ids(a.all()), ids(restoredSessions()); !slices.Equal(got, want) {
		t.Fatalf("premise: the conversations are %q, not the restored ones %q", got, want)
	}

	a.same("right after the start")
	a.awaitHeads("after the start")
	a.same("after the build")
}

// TestHeads_RestoreBuildsMissingHeads (R-DEC-ASSISTANT-SESSION-HEADS, row „Rücksicherung gelungen“): a backup, which
// is taken while the start builds the heads of conversations of a former version, is restored, and the start builds
// the rest of the heads of the restored conversations.
func TestHeads_RestoreBuildsMissingHeads(t *testing.T) {
	srcDir := t.TempDir()
	seed(t, srcDir, restoredSessions()...)
	seeded := openHeadsApp(t, srcDir)
	zipped := seeded.backup()
	seeded.close()

	dir := t.TempDir()
	a := openHeadsApp(t, dir)
	a.oldSessions()
	a.awaitHeads("counter row: before the restore")
	a.restore(zipped)
	a.close()

	a = openHeadsApp(t, dir)
	a.same("right after the start")
	a.awaitHeads("after the start")
	a.same("after the build")
}
