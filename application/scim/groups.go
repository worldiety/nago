// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"cmp"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/user"
	pscim "go.wdy.de/nago/pkg/scim"
	"go.wdy.de/nago/pkg/xslices"
)

type groups struct {
	deps  Deps
	mutex *sync.Mutex
}

func (g *groups) create(subject permission.Auditable, res pscim.Resource) (pscim.Resource, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return nil, err
	}

	g.mutex.Lock()
	defer g.mutex.Unlock()

	name := strings.TrimSpace(res.String("displayName"))
	if name == "" {
		return nil, invalidValue("displayName is required")
	}

	gid, err := g.deps.CreateGroup(user.SU(), group.Group{Name: name, Provisioned: true})
	if err != nil {
		return nil, err
	}

	now := time.Now()
	rec := GroupRecord{ID: gid, DisplayName: name, ExternalID: res.String("externalId"), Created: now, LastModified: now}
	if rec.Resource, err = stored(res, "members"); err == nil {
		if err = g.deps.Groups.Save(rec); err == nil {
			err = g.setMembers(gid, memberIDs(res))
		}
	}

	if err != nil {
		// a provisioned group without record could neither be changed by the directory nor be deleted in nago
		if err := g.deps.DeleteGroup(user.SU(), gid); err != nil {
			slog.Error("scim: cannot roll back a group", "group", gid, "err", err)
		}

		if err := g.deps.Groups.DeleteByID(gid); err != nil {
			slog.Error("scim: cannot roll back the record of a group", "group", gid, "err", err)
		}

		return nil, err
	}

	return g.resource(rec)
}

func (g *groups) find(subject permission.Auditable, id string) (pscim.Resource, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return nil, err
	}

	rec, err := g.record(id)
	if err != nil {
		return nil, err
	}

	return g.resource(rec)
}

func (g *groups) replace(subject permission.Auditable, id string, res pscim.Resource) (pscim.Resource, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return nil, err
	}

	g.mutex.Lock()
	defer g.mutex.Unlock()

	rec, err := g.record(id)
	if err != nil {
		return nil, err
	}

	return g.update(rec, res)
}

func (g *groups) patch(subject permission.Auditable, id string, patch pscim.PatchRequest) (pscim.Resource, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return nil, err
	}

	g.mutex.Lock()
	defer g.mutex.Unlock()

	rec, err := g.record(id)
	if err != nil {
		return nil, err
	}

	current, err := g.resource(rec)
	if err != nil {
		return nil, err
	}

	res := current.Clone()
	if err := patch.Apply(res, pscim.SchemaGroup); err != nil {
		return nil, err
	}

	return g.update(rec, res)
}

func (g *groups) update(rec GroupRecord, res pscim.Resource) (pscim.Resource, error) {
	name := strings.TrimSpace(res.String("displayName"))
	if name == "" {
		return nil, invalidValue("displayName is required")
	}

	optGrp, err := g.deps.FindGroupByID(user.SU(), rec.ID)
	if err != nil {
		return nil, err
	}

	if optGrp.IsNone() {
		return nil, notFound("Group", string(rec.ID))
	}

	if grp := optGrp.Unwrap(); grp.Name != name {
		grp.Name = name
		if err := g.deps.UpdateGroup(user.SU(), grp); err != nil {
			return nil, err
		}
	}

	if err := g.setMembers(rec.ID, memberIDs(res)); err != nil {
		return nil, err
	}

	rec.DisplayName = name
	rec.ExternalID = res.String("externalId")
	rec.LastModified = time.Now()
	if rec.Resource, err = stored(res, "members"); err != nil {
		return nil, err
	}

	if err := g.deps.Groups.Save(rec); err != nil {
		return nil, err
	}

	return g.resource(rec)
}

func (g *groups) delete(subject permission.Auditable, id string) error {
	if err := subject.Audit(PermProvision); err != nil {
		return err
	}

	g.mutex.Lock()
	defer g.mutex.Unlock()

	rec, err := g.record(id)
	if err != nil {
		return err
	}

	// the memberships and roles of the group go with it, see Configurator.RDB
	if err := g.deps.DeleteGroup(user.SU(), rec.ID); err != nil {
		return err
	}

	return g.deps.Groups.DeleteByID(rec.ID)
}

func (g *groups) list(subject permission.Auditable, query pscim.Query) (pscim.ListResponse, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return pscim.ListResponse{}, err
	}

	var recs []GroupRecord
	for rec, err := range g.deps.Groups.All() {
		if err != nil {
			return pscim.ListResponse{}, err
		}

		recs = append(recs, rec)
	}

	slices.SortFunc(recs, func(a, b GroupRecord) int {
		return cmp.Or(a.Created.Compare(b.Created), strings.Compare(string(a.ID), string(b.ID)))
	})

	var all []pscim.Resource
	for _, rec := range recs {
		r, err := g.resource(rec)
		if err != nil {
			if pscim.AsError(err).Status == 404 {
				continue
			}

			return pscim.ListResponse{}, err
		}

		all = append(all, r)
	}

	return query.List(all), nil
}

func (g *groups) record(id string) (GroupRecord, error) {
	optRec, err := g.deps.Groups.FindByID(group.ID(id))
	if err != nil {
		return GroupRecord{}, err
	}

	if optRec.IsNone() {
		return GroupRecord{}, notFound("Group", id)
	}

	return optRec.Unwrap(), nil
}

// resource returns the resource of the record with the current members.
func (g *groups) resource(rec GroupRecord) (pscim.Resource, error) {
	optGrp, err := g.deps.FindGroupByID(user.SU(), rec.ID)
	if err != nil {
		return nil, err
	}

	if optGrp.IsNone() {
		// the group has been deleted by an administrator
		if err := g.deps.Groups.DeleteByID(rec.ID); err != nil {
			return nil, err
		}

		return nil, notFound("Group", string(rec.ID))
	}

	r, err := withMeta(rec.Resource, string(rec.ID), "Group", pscim.SchemaGroup, rec.Created, rec.LastModified)
	if err != nil {
		return nil, err
	}

	members := []any{}
	for uid, err := range g.members(rec.ID) {
		if err != nil {
			return nil, err
		}

		members = append(members, map[string]any{"value": string(uid), "type": "User"})
	}

	set(r, "members", members)
	return r, nil
}

// members returns the accounts, which are members of the group. The result is read at once, because a query must
// not yield to a caller, which may query again, while it scans.
func (g *groups) members(gid group.ID) func(yield func(user.ID, error) bool) {
	return func(yield func(user.ID, error) bool) {
		triples, err := xslices.Collect2(g.deps.RDB.Query(rebac.Select().
			Where().Source().Is(group.Namespace, rebac.Instance(gid)).
			Where().Relation().Has(rebac.Member).
			Where().Target().IsNamespace(user.Namespace),
		))
		if err != nil {
			yield("", err)
			return
		}

		for _, triple := range triples {
			if !yield(user.ID(triple.Target.Instance), nil) {
				return
			}
		}
	}
}

// setMembers makes the given accounts the members of the group. Only accounts, which the directory has provisioned,
// can be members, others are ignored, also because a directory may send a group before its members.
func (g *groups) setMembers(gid group.ID, want []user.ID) error {
	current := map[user.ID]bool{}
	for uid, err := range g.members(gid) {
		if err != nil {
			return err
		}

		current[uid] = true
	}

	for _, uid := range want {
		if current[uid] {
			delete(current, uid)
			continue
		}

		optRec, err := g.deps.Users.FindByID(uid)
		if err != nil {
			return err
		}

		if optRec.IsNone() {
			slog.Warn("scim: ignored a member of a group, which is not provisioned", "group", gid, "member", uid)
			continue
		}

		if err := g.deps.RDB.Put(membership(gid, uid)); err != nil {
			return err
		}
	}

	for uid := range current {
		if err := g.deps.RDB.Delete(membership(gid, uid)); err != nil {
			return err
		}
	}

	return nil
}

func membership(gid group.ID, uid user.ID) rebac.Triple {
	return rebac.Triple{
		Source:   rebac.Entity{Namespace: group.Namespace, Instance: rebac.Instance(gid)},
		Relation: rebac.Member,
		Target:   rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(uid)},
	}
}

// memberIDs returns the accounts of the members. Members, which are groups, are ignored: neither Microsoft Entra ID
// nor nago support nested groups.
func memberIDs(res pscim.Resource) []user.ID {
	v, ok := res.Get("members")
	if !ok {
		return nil
	}

	list, _ := v.([]any)
	var ids []user.ID
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}

		if strings.EqualFold(str(m, "type"), "Group") {
			continue
		}

		if id := strings.TrimSpace(str(m, "value")); id != "" && !slices.Contains(ids, user.ID(id)) {
			ids = append(ids, user.ID(id))
		}
	}

	return ids
}
