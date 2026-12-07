// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package nagotest_test

import (
	"errors"
	"os"
	"testing"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/internal/testseam"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/std"
)

func accountEntity(id user.ID) rebac.Entity {
	return rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(id)}
}

// TestIAMAccountsAreMembers: an account of the kit becomes a member of a role, of a group and of a role by a group,
// while the same call for an id without an account is refused. An account added later behaves like one of the start.
func TestIAMAccountsAreMembers(t *testing.T) {
	ways := []struct {
		name string
		give func(k *nagotest.IAMKit, uid user.ID) error
	}{
		{"AddRoleMembers", func(k *nagotest.IAMKit, uid user.ID) error {
			return k.Users.AddRoleMembers(user.SU(), "r", []user.ID{uid})
		}},
		{"AddGroupMembers", func(k *nagotest.IAMKit, uid user.ID) error {
			return k.Users.AddGroupMembers(user.SU(), "g", []user.ID{uid})
		}},
	}

	accounts := []struct {
		name    string
		uid     user.ID
		prepare func(t *testing.T, k *nagotest.IAMKit)
		member  bool
	}{
		{"account of the start", "lea", func(t *testing.T, k *nagotest.IAMKit) {}, true},
		{"account added later", "otto", func(t *testing.T, k *nagotest.IAMKit) { k.AddAccounts(t, "otto") }, true},
		{"no account", "otto", func(t *testing.T, k *nagotest.IAMKit) {}, false},
	}

	for _, w := range ways {
		for _, a := range accounts {
			t.Run(w.name+"/"+a.name, func(t *testing.T) {
				k := nagotest.IAM(t, "lea", "gina")
				if _, err := k.Roles.Create(user.SU(), role.Role{ID: "r", Name: "Rolle"}); err != nil {
					t.Fatal(err)
				}

				if _, err := k.Groups.Create(user.SU(), group.Group{ID: "g", Name: "Gruppe"}); err != nil {
					t.Fatal(err)
				}

				if err := k.Users.UpdateRoleGroups(user.SU(), "r", []group.ID{"g"}); err != nil {
					t.Fatal(err)
				}

				a.prepare(t, k)

				err := w.give(k, a.uid)
				if a.member && err != nil {
					t.Fatalf("expected success, got %v", err)
				}

				if !a.member && err == nil {
					t.Fatal("expected a refusal for an id without an account")
				}

				rdb := std.Must(k.Cfg.RDB())
				if has := std.Must(role.HasMember(rdb, "r", accountEntity(a.uid))); has != a.member {
					t.Fatalf("expected role r for %s: %v, got %v", a.uid, a.member, has)
				}
			})
		}
	}
}

// TestIAMAccountsAreReal: an account of the kit has the promised properties and is found by every lookup of the user
// management, also if it has been added after the index of mail addresses has been built.
func TestIAMAccountsAreReal(t *testing.T) {
	k := nagotest.IAM(t, "lea")

	// builds the index of mail addresses
	if std.Must(k.Users.EMailUsed("nobody@example.test")) {
		t.Fatal("premise: an unknown address must be unused")
	}

	k.AddAccounts(t, "Gina")

	cases := []struct {
		uid       user.ID
		mail      user.Email
		firstname string
	}{
		{"lea", "lea@example.test", "Lea"},
		{"Gina", "gina@example.test", "Gina"},
	}

	for _, c := range cases {
		t.Run(string(c.uid), func(t *testing.T) {
			usr := std.Must(k.Users.FindByID(user.SU(), c.uid))
			if usr.IsNone() {
				t.Fatal("no account")
			}

			if got := usr.Unwrap(); got.Email != c.mail || got.Contact.Firstname != c.firstname || !got.EMailVerified || !got.Enabled() {
				t.Fatalf("unexpected account %+v", got)
			}

			byMail := std.Must(k.Users.FindByMail(user.SU(), c.mail))
			if byMail.IsNone() || byMail.Unwrap().ID != c.uid {
				t.Fatalf("FindByMail(%s) found %v", c.mail, byMail)
			}

			subject := std.Must(k.Users.SubjectFromUser(user.SU(), c.uid))
			if subject.IsNone() || !subject.Unwrap().Valid() || subject.Unwrap().ID() != c.uid {
				t.Fatal("the subject of the account is not valid")
			}

			// the address is taken for a regular account, as for any other account
			_, err := k.Users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "X", Email: c.mail})
			if err == nil {
				t.Fatal("Create took an address of an account of the kit")
			}
		})
	}

	// counterpart: a free address is taken by Create
	if _, err := k.Users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "X", Email: "x@example.test"}); err != nil {
		t.Fatalf("Create refused a free address: %v", err)
	}
}

// TestIAMAccountDeleted: deleting an account of the kit publishes user.Deleted and removes its memberships, like for
// any other account.
func TestIAMAccountDeleted(t *testing.T) {
	k := nagotest.IAM(t, "lea")
	if _, err := k.Roles.Create(user.SU(), role.Role{ID: "r", Name: "Rolle"}); err != nil {
		t.Fatal(err)
	}

	if err := k.Users.AddRoleMembers(user.SU(), "r", []user.ID{"lea"}); err != nil {
		t.Fatal(err)
	}

	deleted := make(chan user.Deleted, 1)
	defer events.SubscribeFor(k.Cfg.EventBus(), func(evt user.Deleted) { deleted <- evt })()

	if err := k.Users.Delete(user.SU(), "lea"); err != nil {
		t.Fatal(err)
	}

	if evt := <-deleted; evt.ID != "lea" || evt.Email != "lea@example.test" {
		t.Fatalf("unexpected event %+v", evt)
	}

	if std.Must(role.HasMember(std.Must(k.Cfg.RDB()), "r", accountEntity("lea"))) {
		t.Fatal("the deleted account is still a member")
	}
}

// TestIAMSaveAccountRefusesTakenKeys: an id or an address, which is taken, is refused without effect; a free pair is
// saved.
func TestIAMSaveAccountRefusesTakenKeys(t *testing.T) {
	cases := []struct {
		name string
		usr  user.User
		ok   bool
	}{
		{"id taken", user.User{ID: "lea", Email: "neu@example.test", EMailVerified: true, Status: user.Enabled{}}, false},
		{"address taken, other case", user.User{ID: "neu", Email: "LEA@example.test", EMailVerified: true, Status: user.Enabled{}}, false},
		{"empty id", user.User{ID: "", Email: "leer@example.test"}, false},
		{"invalid address", user.User{ID: "neu", Email: "kein-mail"}, false},
		{"both free", user.User{ID: "neu", Email: "neu@example.test", EMailVerified: true, Status: user.Enabled{}}, true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k := nagotest.IAM(t, "lea")
			before := std.Must(k.Users.CountUsers())

			err := testseam.SaveAccount(k.Cfg, c.usr)
			if c.ok != (err == nil) {
				t.Fatalf("expected success %v, got %v", c.ok, err)
			}

			if !c.ok && c.usr.ID == "lea" && !errors.Is(err, os.ErrExist) {
				t.Fatalf("expected os.ErrExist, got %v", err)
			}

			want := before
			if c.ok {
				want++
			}

			if got := std.Must(k.Users.CountUsers()); got != want {
				t.Fatalf("expected %d accounts, got %d", want, got)
			}
		})
	}
}

// iterationTB runs the cleanups of one iteration of a benchmark at its end, so that the benchmark measures the whole
// life of a kit, including closing its stores.
type iterationTB struct {
	testing.TB
	cleanups []func()
}

func (t *iterationTB) Cleanup(f func()) {
	t.cleanups = append(t.cleanups, f)
}

func (t *iterationTB) TempDir() string {
	dir, err := os.MkdirTemp("", "nagotest-iam-")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func (t *iterationTB) finish() {
	for i := len(t.cleanups) - 1; i >= 0; i-- {
		t.cleanups[i]()
	}
}

// BenchmarkIAM measures one kit with three accounts from creation to the removal of its directory. The target is
// clearly below 100 ms per kit.
func BenchmarkIAM(b *testing.B) {
	for b.Loop() {
		tb := &iterationTB{TB: b}
		nagotest.IAM(tb, "lea", "gina", "otto")
		tb.finish()
	}
}
