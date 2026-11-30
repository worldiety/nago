// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/application/user"
	pscim "go.wdy.de/nago/pkg/scim"
)

type users struct {
	deps  Deps
	mutex *sync.Mutex
}

func (u *users) create(subject permission.Auditable, res pscim.Resource) (pscim.Resource, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return nil, err
	}

	u.mutex.Lock()
	defer u.mutex.Unlock()

	userName := res.String("userName")
	if strings.TrimSpace(userName) == "" {
		return nil, invalidValue("userName is required")
	}

	if _, ok, err := u.recordByUserName(userName, ""); err != nil {
		return nil, err
	} else if ok {
		return nil, uniqueness(fmt.Sprintf("userName %s is already provisioned", userName))
	}

	data, err := u.provisioned(res)
	if err != nil {
		return nil, err
	}

	// an existing account is taken over like by the single sign-on, otherwise the directory would never link it,
	// because it does not search again after a conflict
	optUsr, err := u.deps.FindProvisionable(user.SU(), data.NLSUserID, data.Email)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			u.deps.Status.Conflict(Conflict{At: time.Now(), UserName: userName, Email: string(data.Email), Detail: "Die E-Mail-Adresse gehört bereits zu einem Konto mit einer anderen Objekt-ID des Identitätsanbieters."})
			return nil, uniqueness(fmt.Sprintf("the account of %s belongs to a different external identity", data.Email))
		}

		return nil, err
	}

	var id user.ID
	if optUsr.IsSome() {
		id = optUsr.Unwrap().ID
		if optRec, err := u.deps.Users.FindByID(id); err != nil {
			return nil, err
		} else if optRec.IsSome() {
			u.deps.Status.Conflict(Conflict{At: time.Now(), UserName: userName, Email: string(data.Email), Detail: fmt.Sprintf("Das Konto ist bereits mit %s verknüpft.", optRec.Unwrap().UserName)})
			return nil, uniqueness(fmt.Sprintf("the account of %s is already provisioned", data.Email))
		}
	}

	id, err = u.deps.Provision(user.SU(), id, data)
	if err != nil {
		return nil, provisionErr(err)
	}

	now := time.Now()
	rec := UserRecord{ID: id, UserName: userName, ExternalID: res.String("externalId"), Created: now, LastModified: now}
	if rec.Resource, err = stored(res, "active"); err != nil {
		return nil, err
	}

	if err := u.deps.Users.Save(rec); err != nil {
		return nil, err
	}

	u.deps.Status.Resolve(userName)
	return u.resource(rec)
}

func (u *users) find(subject permission.Auditable, id string) (pscim.Resource, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return nil, err
	}

	rec, err := u.record(id)
	if err != nil {
		return nil, err
	}

	return u.resource(rec)
}

func (u *users) replace(subject permission.Auditable, id string, res pscim.Resource) (pscim.Resource, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return nil, err
	}

	u.mutex.Lock()
	defer u.mutex.Unlock()

	rec, err := u.record(id)
	if err != nil {
		return nil, err
	}

	// an account, which has been deleted in the meantime, is unknown
	if _, err := u.resource(rec); err != nil {
		return nil, err
	}

	return u.update(rec, res)
}

func (u *users) patch(subject permission.Auditable, id string, patch pscim.PatchRequest) (pscim.Resource, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return nil, err
	}

	u.mutex.Lock()
	defer u.mutex.Unlock()

	rec, err := u.record(id)
	if err != nil {
		return nil, err
	}

	current, err := u.resource(rec)
	if err != nil {
		return nil, err
	}

	res := current.Clone()
	if err := patch.Apply(res, pscim.SchemaUser); err != nil {
		return nil, err
	}

	return u.update(rec, res)
}

func (u *users) update(rec UserRecord, res pscim.Resource) (pscim.Resource, error) {
	userName := res.String("userName")
	if strings.TrimSpace(userName) == "" {
		return nil, invalidValue("userName is required")
	}

	if _, ok, err := u.recordByUserName(userName, rec.ID); err != nil {
		return nil, err
	} else if ok {
		return nil, uniqueness(fmt.Sprintf("userName %s is already provisioned", userName))
	}

	data, err := u.provisioned(res)
	if err != nil {
		return nil, err
	}

	if _, err := u.deps.Provision(user.SU(), rec.ID, data); err != nil {
		return nil, provisionErr(err)
	}

	rec.UserName = userName
	rec.ExternalID = res.String("externalId")
	rec.LastModified = time.Now()
	if rec.Resource, err = stored(res, "active"); err != nil {
		return nil, err
	}

	if err := u.deps.Users.Save(rec); err != nil {
		return nil, err
	}

	return u.resource(rec)
}

func (u *users) delete(subject permission.Auditable, id string) error {
	if err := subject.Audit(PermProvision); err != nil {
		return err
	}

	u.mutex.Lock()
	defer u.mutex.Unlock()

	rec, err := u.record(id)
	if err != nil {
		return err
	}

	cfg := settings.ReadGlobal[Settings](u.deps.LoadGlobal)
	if err := u.deps.Unprovision(user.SU(), rec.ID, cfg.DeletionPeriod()); err != nil {
		return err
	}

	return u.deps.Users.DeleteByID(rec.ID)
}

func (u *users) list(subject permission.Auditable, query pscim.Query) (pscim.ListResponse, error) {
	if err := subject.Audit(PermProvision); err != nil {
		return pscim.ListResponse{}, err
	}

	var all []pscim.Resource
	var recs []UserRecord
	for rec, err := range u.deps.Users.All() {
		if err != nil {
			return pscim.ListResponse{}, err
		}

		recs = append(recs, rec)
	}

	// a stable order for the pagination
	slices.SortFunc(recs, func(a, b UserRecord) int {
		return cmp.Or(a.Created.Compare(b.Created), strings.Compare(string(a.ID), string(b.ID)))
	})

	for _, rec := range recs {
		r, err := u.resource(rec)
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

// record returns the record of the id. A record, whose account has been deleted in the meantime, is removed.
func (u *users) record(id string) (UserRecord, error) {
	optRec, err := u.deps.Users.FindByID(user.ID(id))
	if err != nil {
		return UserRecord{}, err
	}

	if optRec.IsNone() {
		return UserRecord{}, notFound("User", id)
	}

	return optRec.Unwrap(), nil
}

// resource returns the resource of the record with the current state of the account.
func (u *users) resource(rec UserRecord) (pscim.Resource, error) {
	optUsr, err := u.deps.FindUserByID(user.SU(), rec.ID)
	if err != nil {
		return nil, err
	}

	if optUsr.IsNone() {
		// the account has been deleted at its deletion mark or by an administrator
		if err := u.deps.Users.DeleteByID(rec.ID); err != nil {
			return nil, err
		}

		return nil, notFound("User", string(rec.ID))
	}

	r, err := withMeta(rec.Resource, string(rec.ID), "User", pscim.SchemaUser, rec.Created, rec.LastModified)
	if err != nil {
		return nil, err
	}

	set(r, "active", optUsr.Unwrap().Enabled())
	return r, nil
}

// recordByUserName returns the record with the user name (case-insensitive), except the one of the given account.
func (u *users) recordByUserName(userName string, except user.ID) (UserRecord, bool, error) {
	for rec, err := range u.deps.Users.All() {
		if err != nil {
			return UserRecord{}, false, err
		}

		if rec.ID != except && strings.EqualFold(rec.UserName, userName) {
			return rec, true, nil
		}
	}

	return UserRecord{}, false, nil
}

// provisioned maps the resource to the account.
func (u *users) provisioned(res pscim.Resource) (user.ProvisionedUser, error) {
	cfg := settings.ReadGlobal[Settings](u.deps.LoadGlobal)

	mail := mailOf(res)
	if mail == "" {
		return user.ProvisionedUser{}, invalidValue("a mail address is required, either as emails or as userName")
	}

	active := true
	if v, ok := res.Get("active"); ok {
		b, ok := pscim.Bool(v)
		if !ok {
			return user.ProvisionedUser{}, invalidValue(fmt.Sprintf("active must be a boolean, got %v", v))
		}

		active = b
	}

	data := user.ProvisionedUser{
		Email:             user.Email(mail),
		Firstname:         res.String("name.givenName"),
		Lastname:          res.String("name.familyName"),
		Position:          res.String("title"),
		CompanyName:       res.String(pscim.SchemaEnterpriseUser + ":organization"),
		Phone:             res.String(`phoneNumbers[type eq "work"].value`),
		MobilePhone:       res.String(`phoneNumbers[type eq "mobile"].value`),
		PreferredLanguage: res.String("preferredLanguage"),
		Active:            active,
		DeleteAfter:       cfg.DeletionPeriod(),
	}

	if data.Firstname == "" && data.Lastname == "" {
		data.Firstname = res.String("displayName")
	}

	if cfg.ExternalIDIsObjectID {
		data.NLSUserID = user.NLSUserID(res.String("externalId"))
	}

	return data, nil
}

// mailOf returns the work address, the primary address, the first address or the user name, if it is an address.
func mailOf(res pscim.Resource) string {
	for _, path := range []string{`emails[type eq "work"].value`, `emails[primary eq true].value`} {
		if v := strings.TrimSpace(res.String(path)); v != "" {
			return v
		}
	}

	if v, ok := res.Get("emails"); ok {
		if list, ok := v.([]any); ok {
			for _, e := range list {
				if m, ok := e.(map[string]any); ok {
					if v := strings.TrimSpace(str(m, "value")); v != "" {
						return v
					}
				}
			}
		}
	}

	if userName := strings.TrimSpace(res.String("userName")); user.Email(userName).Valid() {
		return userName
	}

	return ""
}

func provisionErr(err error) error {
	switch {
	case errors.Is(err, user.EMailAlreadyInUseErr):
		return uniqueness("the mail address is used by another account")
	case errors.Is(err, user.InvalidEMailErr):
		return invalidValue("the mail address is invalid")
	case errors.Is(err, os.ErrPermission):
		return uniqueness("the account or the externalId belongs to a different external identity")
	case errors.Is(err, os.ErrNotExist):
		return notFound("User", "")
	default:
		return err
	}
}
