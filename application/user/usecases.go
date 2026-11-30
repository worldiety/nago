// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package user

import (
	"context"
	"iter"
	"strings"
	"sync"
	"time"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/consent"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/image"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/std"
	"golang.org/x/text/language"
)

const Namespace rebac.Namespace = "nago.iam.user"

type Repository data.Repository[User, ID]

type Create func(subject permission.Auditable, model ShortRegistrationUser) (User, error)
type FindByID func(subject permission.Auditable, id ID) (option.Opt[User], error)
type FindByMail func(subject permission.Auditable, email Email) (option.Opt[User], error)

type EMailUsed func(email Email) (bool, error)
type FindAll func(subject permission.Auditable) iter.Seq2[User, error]

type FindAllIdentifiers func(subject permission.Auditable) iter.Seq2[ID, error]
type ChangeOtherPassword func(subject AuditableUser, uid ID, pwd Password, pwdRepeated Password) error
type ChangeMyPassword func(subject AuditableUser, oldPassword, newPassword, newRepeated Password) error

// Delete removes the user account and publishes [Deleted], so that modules can remove their personal data.
type Delete func(subject permission.Auditable, id ID) error
type UpdateMyContact func(subject AuditableUser, contact Contact) error
type UpdateOtherContact func(subject AuditableUser, id ID, contact Contact) error
type UpdateOtherRoles func(subject AuditableUser, id ID, roles []role.ID) error
type UpdateOtherPermissions func(subject AuditableUser, id ID, permissions []permission.ID) error

// UpdateOtherGroups replaces the groups of the user. The memberships in provisioned groups are kept and cannot be
// added, because they belong to the external directory, see [group.Group.Provisioned].
type UpdateOtherGroups func(subject AuditableUser, id ID, groups []group.ID) error

// ProvisionedUser is the state of an account as an external directory like Microsoft Entra ID reports it by SCIM,
// see [Provision].
type ProvisionedUser struct {
	// NLSUserID is the stable identifier of the person within the identity provider, e.g. the Entra object id. It is
	// optional, but the single sign-on finds an account by it before it tries the mail address.
	NLSUserID         NLSUserID
	Email             Email
	Firstname         string
	Lastname          string
	Position          string
	CompanyName       string
	Phone             string
	MobilePhone       string
	PreferredLanguage string

	// Active false disables the account and marks it for deletion after DeleteAfter, see [User.DeleteAt]. Active
	// true enables the account and removes the mark.
	Active      bool
	DeleteAfter time.Duration
}

// FindProvisionable finds the account of a person like the single sign-on does: first by the identifier of the
// identity provider and then by the mail address. It returns an error wrapping [os.ErrPermission], if the account of
// the mail address belongs to a different identifier, because the mail address alone must never be enough to take
// over an account.
type FindProvisionable func(subject permission.Auditable, nlsID NLSUserID, email Email) (option.Opt[User], error)

// Provision creates or updates an account on behalf of an external directory and marks it as
// [User.Provisioned]. An empty id creates a new account:
//   - with single sign-on (see [Settings.HasSSO]) it is an account of the login service without a password,
//   - otherwise it gets a random password, which must be changed, and the person gets the verification mail, if
//     the account is active.
//
// A new account gets the default roles and groups of the single sign-on, an existing one keeps its roles and
// groups. An existing account keeps its way to sign in as well, including its password. Deactivating marks the account for
// deletion, but only when it changes from active to inactive or becomes provisioned, so that a removed mark stays
// removed, until the directory activates and deactivates the account again.
type Provision func(subject permission.Auditable, id ID, data ProvisionedUser) (ID, error)

// Unprovision releases the account from the external directory, e.g. after the person has been deleted there. The
// account is disabled and marked for deletion after deleteAfter, unless it has been marked already.
type Unprovision func(subject permission.Auditable, id ID, deleteAfter time.Duration) error

// ScheduleDeletion sets or, with the zero time, removes the deletion mark of the account, see [User.DeleteAt].
type ScheduleDeletion func(subject permission.Auditable, id ID, at time.Time) error

// DeleteDue deletes all accounts, whose deletion mark has been reached, see [User.DeleteAt], and returns their
// number. A failure does not stop the deletion of the other accounts.
type DeleteDue func(subject permission.Auditable) (int, error)

// InheritedMember is a user, who inherits a role by a group, see [ListInheritedRoleMembers].
type InheritedMember struct {
	User ID
	Via  group.ID
}

// ListGroupMembers returns the users, which are members of the group.
type ListGroupMembers func(subject AuditableUser, gid group.ID) iter.Seq2[ID, error]

// AddGroupMembers adds the users to the group. It refuses a provisioned group, see [group.Group.Provisioned].
type AddGroupMembers func(subject AuditableUser, gid group.ID, users []ID) error

// RemoveGroupMembers removes the users from the group. It refuses a provisioned group.
type RemoveGroupMembers func(subject AuditableUser, gid group.ID, users []ID) error

// ListRoleMembers returns the users, which have been assigned the role directly. See [ListInheritedRoleMembers] for
// the users, who have the role by a group.
type ListRoleMembers func(subject AuditableUser, rid role.ID) iter.Seq2[ID, error]

// AddRoleMembers assigns the role to the users directly.
type AddRoleMembers func(subject AuditableUser, rid role.ID, users []ID) error

// RemoveRoleMembers removes the direct assignment of the role from the users. Users, who inherit the role by a
// group, keep it.
type RemoveRoleMembers func(subject AuditableUser, rid role.ID, users []ID) error

// ListInheritedRoleMembers returns the users, which inherit the role by its groups. A user, who is a member of more
// than one of these groups, is returned once for every group.
type ListInheritedRoleMembers func(subject AuditableUser, rid role.ID) iter.Seq2[InheritedMember, error]

// ListRoleGroups returns the groups, which have the role. Their members inherit it.
type ListRoleGroups func(subject AuditableUser, rid role.ID) iter.Seq2[group.ID, error]

// UpdateRoleGroups replaces the groups, which have the role.
type UpdateRoleGroups func(subject AuditableUser, rid role.ID, groups []group.ID) error

// ListGroupRoles returns the roles of the group, which its members inherit.
type ListGroupRoles func(subject AuditableUser, gid group.ID) iter.Seq2[role.ID, error]

// UpdateGroupRoles replaces the roles of the group. This works for provisioned groups as well, because the roles
// belong to nago and not to the external directory.
type UpdateGroupRoles func(subject AuditableUser, gid group.ID, roles []role.ID) error

// ListInheritedRoles returns the roles, which the user inherits by its groups, see [role.Memberships]. A valid user
// can always read its own roles.
type ListInheritedRoles func(subject AuditableUser, uid ID) iter.Seq2[role.Membership, error]

// ChangeOtherEmail sets a new email for the given user. The new address is applied immediately, but the
// account is marked as unverified and a new verification mail is triggered through the [EMailChanged] event,
// if notifyUser is set.
//
// Note that this intentionally also works for SSO/NLS managed users: if the mail has been changed within the
// identity provider, an admin must be able to fix the local address manually, so that the matching
// in [MergeSingleSignOnUser] works again.
type ChangeOtherEmail func(subject AuditableUser, id ID, newEmail Email, notifyUser bool) error

type AddUserToGroup func(subject AuditableUser, id ID, group group.ID) error

type ReadMyContact func(subject AuditableUser) (Contact, error)

// SubjectFromUser returns a subject view for the given user ID. This view can be leaked as long as required and
// updates itself automatically, if the underlying data changes. But keep in mind, that this does not
// mean, that a User (or Subject) is actually logged into a [core.Window]. A window, a session and a subject
// view have NO direct relationship with each other. The process of session handling and logging in and out
// will update the Window reference and the session persistence. It does never make a user invalid.
type SubjectFromUser func(subject permission.Auditable, id ID) (option.Opt[Subject], error)
type EnableBootstrapAdmin func(aliveUntil time.Time, password Password) (ID, error)

// SysUser returns the always mighty build-in system user. This user never authenticates but can always
// be used from the code side to invoke any auditable use case. Use it with caution and only if necessary.
// Never use it, if you could instead pass an authenticated user. Typical scenarios are
// automations, cron jobs, scheduled processes or data(base) migrations.
type SysUser func() Subject

// GetAnonUser returns an anonymous user which has all the declared permissions, roles and groups defined by the
// settings. Note, that the anon user has english as its default language. We currently don't plan to
// change that, for logical and performance implications.
type GetAnonUser func() Subject

// AuthenticateByPassword checks mail and password and returns the view of the user to the caller.
type AuthenticateByPassword func(email Email, password Password) (std.Option[User], error)

type ConfirmMail func(userId ID, code string) error

type ResetVerificationCode func(uid ID, lifetime time.Duration) (code string, err error)

type ResetPasswordRequestCode func(mail Email, lifetime time.Duration) (code string, err error)

type RequiresPasswordChange func(uid ID) (bool, error)

type ChangePasswordWithCode func(uid ID, code string, newPassword Password, newRepeated Password) error

// DisplayName leaks information details about the given user, if you already know that the ID is there.
// The returned information may be stale, to improve performance.
type DisplayName func(uid ID) Compact

type UpdateAccountStatus func(subject permission.Auditable, id ID, status AccountStatus) error

type UpdateVerification func(subject permission.Auditable, id ID, verified bool) error

type UpdateVerificationByMail func(subject permission.Auditable, mail Email, verified bool) error

type CountUsers func() (int, error)

// Consent either approves or revokes a given consent. Usually, this is something caused by GDPR concerns.
// If the [consent.Action.At] time is the zero value, the current time stamp is inserted.
type Consent func(subject AuditableUser, user ID, consentID consent.ID, action consent.Action) error

type LoadSettings func(subject AuditableUser) Settings

// ListGroups returns all groups which the given user is a member of according to the ReBAC system.
// A valid user can always read its own groups.
type ListGroups func(subject AuditableUser, uid ID) iter.Seq2[group.ID, error]

// ListRoles returns all roles which the given user is a member of according to the ReBAC system.
// A valid user can always read its own roles.
type ListRoles func(subject AuditableUser, uid ID) iter.Seq2[role.ID, error]

// ListGlobalPermissions returns all global permissions which the given user is a member of according to the ReBAC
// system. A global permission has the permission id as a relation and as target [rebac.Global] and [rebac.AllInstances].
// A valid user can always read its own global permissions.
type ListGlobalPermissions func(subject AuditableUser, uid ID) iter.Seq2[permission.ID, error]

type SingleSignOnUser struct {
	// ID is the stable and opaque subject identifier of the identity provider. It is the primary matching
	// criteria, because in contrast to the mail address it never changes. It may be empty, if the connected
	// NLS does not provide it, in which case we fall back to mail based matching.
	ID                NLSUserID
	Firstname         string
	Lastname          string
	Name              string
	Email             Email
	PreferredLanguage string

	Salutation        string
	Title             string
	Position          string
	CompanyName       string
	City              string
	PostalCode        string
	State             string
	Country           string
	ProfessionalGroup string
	MobilePhone       string
	AboutMe           string
}

func (u SingleSignOnUser) FirstName() string {
	if u.Firstname != "" {
		return u.Firstname
	}

	return strings.Split(u.Name, " ")[0]
}

func (u SingleSignOnUser) LastName() string {
	if u.Lastname != "" {
		return u.Lastname
	}

	if tokens := strings.Split(u.Name, " ")[0]; len(tokens) > 1 {
		return strings.Split(u.Name, " ")[1]
	}

	return u.Name
}

// MergeSingleSignOnUser accepts the given user credentials as verified and trusted. If any existing user
// is found with the same mail address, it will be marked as SSO-managed and the password-login and profile editing
// is disabled.
type MergeSingleSignOnUser func(user SingleSignOnUser, avatar []byte) (ID, error)

type ExportFormat int

const (
	ExportCSV ExportFormat = iota
)

type ExportUsersOptions struct {
	Format   ExportFormat
	Language language.Tag
}

type ExportUsers func(subject Subject, users []ID, opts ExportUsersOptions) ([]byte, error)

type Compact struct {
	ID          ID
	Avatar      image.ID
	Displayname string
	Mail        Email
	Valid       bool
}
type UseCases struct {
	Create                   Create
	FindByID                 FindByID
	FindByMail               FindByMail
	FindAll                  FindAll
	ChangeOtherPassword      ChangeOtherPassword
	ChangeMyPassword         ChangeMyPassword
	ChangePasswordWithCode   ChangePasswordWithCode
	Delete                   Delete
	UpdateMyContact          UpdateMyContact
	UpdateOtherContact       UpdateOtherContact
	UpdateOtherRoles         UpdateOtherRoles
	UpdateOtherPermissions   UpdateOtherPermissions
	UpdateOtherGroups        UpdateOtherGroups
	ChangeOtherEmail         ChangeOtherEmail
	ReadMyContact            ReadMyContact
	SubjectFromUser          SubjectFromUser
	EnableBootstrapAdmin     EnableBootstrapAdmin
	SysUser                  SysUser
	AuthenticateByPassword   AuthenticateByPassword
	ConfirmMail              ConfirmMail
	ResetVerificationCode    ResetVerificationCode
	RequiresPasswordChange   RequiresPasswordChange
	ResetPasswordRequestCode ResetPasswordRequestCode
	DisplayName              DisplayName
	UpdateAccountStatus      UpdateAccountStatus
	AddUserToGroup           AddUserToGroup
	UpdateVerification       UpdateVerification
	UpdateVerificationByMail UpdateVerificationByMail
	FindAllIdentifiers       FindAllIdentifiers
	EMailUsed                EMailUsed
	CountUsers               CountUsers
	GetAnonUser              GetAnonUser
	Consent                  Consent
	ExportUsers              ExportUsers
	MergeSingleSignOnUser    MergeSingleSignOnUser

	// deprecated: use rules api
	AddResourcePermissions AddResourcePermissions
	// deprecated: use rules api
	RemoveResourcePermissions RemoveResourcePermissions
	// deprecated: use rules api
	ListResourcePermissions ListResourcePermissions
	// deprecated: use rules api
	GrantPermissions GrantPermissions
	// deprecated: use rules api
	ListGrantedPermissions ListGrantedPermissions
	// deprecated: use rules api
	ListGrantedUsers ListGrantedUsers

	ListGroups            ListGroups
	ListRoles             ListRoles
	ListGlobalPermissions ListGlobalPermissions

	FindProvisionable FindProvisionable
	Provision         Provision
	Unprovision       Unprovision
	ScheduleDeletion  ScheduleDeletion
	DeleteDue         DeleteDue

	ListGroupMembers         ListGroupMembers
	AddGroupMembers          AddGroupMembers
	RemoveGroupMembers       RemoveGroupMembers
	ListRoleMembers          ListRoleMembers
	AddRoleMembers           AddRoleMembers
	RemoveRoleMembers        RemoveRoleMembers
	ListInheritedRoleMembers ListInheritedRoleMembers
	ListRoleGroups           ListRoleGroups
	UpdateRoleGroups         UpdateRoleGroups
	ListGroupRoles           ListGroupRoles
	UpdateGroupRoles         UpdateGroupRoles
	ListInheritedRoles       ListInheritedRoles

	Resources rebac.Resources
}

func NewUseCases(ctx func() context.Context, eventBus events.EventBus, rdb *rebac.DB, loadGlobal settings.LoadGlobal, users data.NotifyRepository[User, ID], roles data.ReadRepository[role.Role, role.ID], groups group.FindAll, findRoleByID role.FindByID, listRolePerms role.ListPermissions, createSrcSet image.CreateSrcSet) UseCases {
	// note: the user index attaches itself to the repository, thus it must be created before any
	// writing use case, otherwise updates would be lost.
	idx := NewUserIndex(users)

	findByMailFn := NewFindByMail(users, idx)
	var globalLock sync.Mutex
	createFn := NewCreate(&globalLock, rdb, loadGlobal, eventBus, findByMailFn, users)

	findByIdFn := NewFindByID(users)
	findAllFn := NewFindAll(users)

	systemFn := NewSystem(ctx)
	enableBootstrapAdminFn := NewEnableBootstrapAdmin(users, systemFn, findByMailFn, rdb)

	changeMyPasswordFn := NewChangeMyPassword(&globalLock, users)
	changeOtherPasswordFn := NewChangeOtherPassword(&globalLock, users)
	changePasswordWithCodeFn := NewChangePasswordWithCode(&globalLock, systemFn, users, changeOtherPasswordFn)
	deleteFn := NewDelete(eventBus, users, rdb)

	authenticateByPasswordFn := NewAuthenticatesByPassword(findByMailFn, systemFn)
	subjectFromUserFn := NewViewOf(ctx, eventBus, users, rdb)

	readMyContactFn := NewReadMyContact(users)

	updateMyContactFn := NewUpdateMyContact(&globalLock, eventBus, users)
	updateOtherContactFn := NewUpdateOtherContact(&globalLock, eventBus, users)
	updateOtherRolesFn := NewUpdateOtherRoles(rdb)
	updateOtherPermissionsFn := NewUpdateOtherPermissions(rdb)
	updateOtherGroupsFn := NewUpdateOtherGroups(rdb, groups)

	confirmMailFn := NewConfirmMail(&globalLock, users)
	resetVerificationCodeFn := NewResetVerificationCode(&globalLock, users)
	requiresPasswordChangeFn := NewRequiresPasswordChange(systemFn, findByIdFn)
	resetPasswordRequestCodeFn := NewResetPasswordRequestCode(&globalLock, systemFn, users, findByMailFn)

	findAllIdentsFn := NewFindAllIdentifiers(users)

	return UseCases{
		Create:                    createFn,
		FindByID:                  findByIdFn,
		FindByMail:                findByMailFn,
		FindAll:                   findAllFn,
		ChangeOtherPassword:       changeOtherPasswordFn,
		ChangeMyPassword:          changeMyPasswordFn,
		Delete:                    deleteFn,
		UpdateMyContact:           updateMyContactFn,
		UpdateOtherContact:        updateOtherContactFn,
		UpdateOtherRoles:          updateOtherRolesFn,
		UpdateOtherPermissions:    updateOtherPermissionsFn,
		UpdateOtherGroups:         updateOtherGroupsFn,
		ChangeOtherEmail:          NewChangeOtherEmail(&globalLock, eventBus, users, idx),
		ReadMyContact:             readMyContactFn,
		SubjectFromUser:           subjectFromUserFn,
		EnableBootstrapAdmin:      enableBootstrapAdminFn,
		SysUser:                   systemFn,
		AuthenticateByPassword:    authenticateByPasswordFn,
		ConfirmMail:               confirmMailFn,
		ResetVerificationCode:     resetVerificationCodeFn,
		RequiresPasswordChange:    requiresPasswordChangeFn,
		ResetPasswordRequestCode:  resetPasswordRequestCodeFn,
		ChangePasswordWithCode:    changePasswordWithCodeFn,
		DisplayName:               NewDisplayName(users, time.Minute*5),
		UpdateAccountStatus:       NewUpdateAccountStatus(&globalLock, users),
		AddUserToGroup:            NewAddUserToGroup(rdb),
		UpdateVerification:        NewUpdateVerification(&globalLock, users),
		UpdateVerificationByMail:  NewUpdateVerificationByMail(&globalLock, users, findByMailFn),
		FindAllIdentifiers:        findAllIdentsFn,
		EMailUsed:                 NewEMailUsed(idx),
		CountUsers:                NewCountUsers(users),
		GetAnonUser:               NewGetAnonUser(ctx, eventBus, loadGlobal, findRoleByID, listRolePerms),
		Consent:                   NewConsent(&globalLock, eventBus, users),
		AddResourcePermissions:    NewAddResourcePermissions(rdb),
		RemoveResourcePermissions: NewRemoveResourcePermissions(rdb),
		ListResourcePermissions:   NewListResourcePermissions(rdb),
		GrantPermissions:          NewGrantPermissions(&globalLock, users, findByIdFn, rdb),
		ListGrantedPermissions:    NewListGrantedPermissions(rdb),
		ListGrantedUsers:          NewListGrantedUsers(rdb),
		ExportUsers:               NewExportUsers(users),
		MergeSingleSignOnUser:     NewMergeSingleSignOnUser(&globalLock, eventBus, users, idx, loadGlobal, createSrcSet, rdb),
		ListGroups:                NewListGroups(rdb),
		ListRoles:                 NewListRoles(rdb),
		ListGlobalPermissions:     NewListGlobalPermissions(rdb),
		FindProvisionable:         NewFindProvisionable(users, idx),
		Provision:                 NewProvision(&globalLock, eventBus, users, idx, loadGlobal, rdb),
		Unprovision:               NewUnprovision(&globalLock, users),
		ScheduleDeletion:          NewScheduleDeletion(&globalLock, users),
		DeleteDue:                 NewDeleteDue(&globalLock, users, deleteFn),
		ListGroupMembers:          NewListGroupMembers(rdb),
		AddGroupMembers:           NewAddGroupMembers(rdb, users, groups),
		RemoveGroupMembers:        NewRemoveGroupMembers(rdb, groups),
		ListRoleMembers:           NewListRoleMembers(rdb),
		AddRoleMembers:            NewAddRoleMembers(rdb, users, roles),
		RemoveRoleMembers:         NewRemoveRoleMembers(rdb),
		ListInheritedRoleMembers:  NewListInheritedRoleMembers(rdb),
		ListRoleGroups:            NewListRoleGroups(rdb),
		UpdateRoleGroups:          NewUpdateRoleGroups(rdb, roles, groups),
		ListGroupRoles:            NewListGroupRoles(rdb),
		UpdateGroupRoles:          NewUpdateGroupRoles(rdb, roles, groups),
		ListInheritedRoles:        NewListInheritedRoles(rdb),
		Resources:                 rebac.NewRepositoryResources(StrResUsers, StrResDesc, users),
	}
}
