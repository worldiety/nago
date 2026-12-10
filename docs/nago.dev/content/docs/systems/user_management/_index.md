---
title: User Management
---

User Management stores the user accounts of your application. It covers the admin side (create, edit, disable
and delete accounts, assign roles, groups and permissions), the self-service side (registration, profile,
contact data, password change and reset, mail verification, GDPR consents) and the accounts which an external
directory provisions by [SCIM](../scim_management/).

![User accounts in the admin center](users.webp)

## Enable

```go
users := std.Must(cfg.UserManagement()) // application.UserManagement
```

You rarely call it yourself: [Session Management](../session_management/) is mandatory and enables User
Management, which in turn enables [Role](../role_management/), [Permission](../permission_management/),
[Group](../group_management/), [Settings](../settings_management/) and [Image](../image_management/)
Management.

`application.UserManagement` has three fields:

- `UseCases user.UseCases` (package `go.wdy.de/nago/application/user`)
- `Registration user.Registration` with the use cases of the self-registration, see below
- `Pages uiuser.Pages` with the paths `Users`, `MyProfile`, `MyContact`, `ConfirmMail`, `ResetPassword` and
  `Register`

### Bootstrap admin

A fresh installation has no users. `EnableBootstrapAdmin` creates or reactivates the account `admin@localhost`
with all `nago.*` permissions until the given time:

```go
std.Must(std.Must(cfg.UserManagement()).UseCases.EnableBootstrapAdmin(time.Now().Add(time.Hour), "%6UbRsCuM8N$auy"))
```

Permissions of your own application are not included, assign them to the admin through a role. For an instance
in production, prefer the [onboarding](../onboarding_management/), which lets the owner of a configured mail
address create the first account.

## Use cases

| Use case                                                                 | Description                                                                         |
|--------------------------------------------------------------------------|-------------------------------------------------------------------------------------|
| `Create`                                                                 | Creates a user, also used at the end of the self-registration.                      |
| `FindByID`, `FindByMail`, `FindAll`, `FindAllIdentifiers`, `CountUsers`  | Look up users.                                                                      |
| `Delete`                                                                 | Deletes an account with all its [relations](../rebac_management/) and publishes `user.Deleted`, so that modules can remove data. |
| `ChangeMyPassword`, `ChangeOtherPassword`, `ChangePasswordWithCode`      | Change the own password, another user's password, or reset it with a code.        |
| `ResetPasswordRequestCode`, `RequiresPasswordChange`                     | Issue a password reset code, check whether a password change is required.          |
| `ReadMyContact`, `UpdateMyContact`, `UpdateOtherContact`                 | Read and update contact data.                                                       |
| `ChangeOtherEmail`                                                       | Changes the login mail of another user, the account becomes unverified.             |
| `UpdateOtherRoles`, `UpdateOtherGroups`, `UpdateOtherPermissions`, `AddUserToGroup` | Assign roles, groups and direct permissions. `UpdateOtherGroups` keeps the memberships in provisioned groups. |
| `ListRoles`, `ListGroups`, `ListGlobalPermissions`                       | Read the roles, groups and global permissions of a user.                            |
| `ListInheritedRoles`                                                     | Lists the roles which a user inherits by its groups.                                |
| `ListGroupMembers`, `AddGroupMembers`, `RemoveGroupMembers`              | Read and change the members of a group; provisioned groups refuse changes.          |
| `ListRoleMembers`, `AddRoleMembers`, `RemoveRoleMembers`, `ListInheritedRoleMembers` | Read and change the direct members of a role, list the users who inherit it by a group. |
| `ListGroupRoles`, `UpdateGroupRoles`, `ListRoleGroups`, `UpdateRoleGroups` | Read and change the roles of groups, which their members inherit.               |
| `UpdateAccountStatus`                                                    | Enables or disables an account; enabling removes a deletion mark.                   |
| `FindProvisionable`, `Provision`, `Unprovision`                          | Find, create or update and release accounts on behalf of an external directory, see [SCIM](../scim_management/). |
| `ScheduleDeletion`, `DeleteDue`                                          | Set or remove the deletion mark of an account, delete all accounts whose mark has been reached. |
| `ConfirmMail`, `ResetVerificationCode`, `UpdateVerification`, `UpdateVerificationByMail` | Mail verification.                                                  |
| `AuthenticateByPassword`                                                 | Checks mail and password.                                                           |
| `SubjectFromUser`, `SysUser`, `GetAnonUser`                              | Subjects for a user ID, for the system (automations, migrations) and for anonymous users. |
| `DisplayName`                                                            | Display name and avatar of a user, cached for five minutes; a changed or deleted user is evicted at once. |
| `EMailUsed`                                                              | Reports whether a mail address is already taken.                                    |
| `Consent`                                                                | Approves or revokes a GDPR consent.                                                 |
| `ExportUsers`                                                            | Exports users as CSV.                                                               |
| `MergeSingleSignOnUser`                                                  | Creates or updates a user from a trusted SSO login, after checking the SSO allow list. |
| `EnableBootstrapAdmin`                                                   | See above.                                                                          |

`AddResourcePermissions`, `RemoveResourcePermissions`, `ListResourcePermissions`, `GrantPermissions`,
`ListGrantedPermissions` and `ListGrantedUsers` are deprecated, use [ReBAC](../rebac_management/) instead.

The system publishes the events `user.Created`, `user.Deleted`, `user.EMailChanged`, `user.ContactUpdated`,
`user.ConsentChanged` and `user.MFACodeCreated`. `user.Created` is also published when the single sign-on creates
a new account, without a mail to the person, because the login service has informed it already.

## Permissions

| Permission                          | Allows to                                  |
|-------------------------------------|--------------------------------------------|
| `nago.user.create`                  | create users                               |
| `nago.user.find_by_id`              | find a user by ID                          |
| `nago.user.find_by_mail`            | find a user by mail                        |
| `nago.user.find_all`                | list all users                             |
| `nago.user.change_other_password`   | change the password of other users         |
| `nago.user.delete`                  | delete users, change their deletion mark   |
| `nago.user.update_other_contact`    | change the contact data of other users     |
| `nago.user.update_other_roles`      | change the roles of other users            |
| `nago.user.update_other_permissions`| change the permissions of other users      |
| `nago.user.update_other_groups`     | change the groups of other users           |
| `nago.user.update_account_status`   | enable or disable accounts                 |
| `nago.user.change_other_email`      | change the mail address of other users     |
| `nago.user.export_users`            | export users                               |
| `nago.user.consent_other`           | set consents of other users                |
| `nago.user.provision`               | provision accounts on behalf of an external directory |

The members of a group are changed with `nago.user.update_other_groups`. If the group has roles, adding members
requires `nago.user.update_other_roles` as well, because the new members get these roles. The roles of a group
and the groups of a role are changed with `nago.user.update_other_roles`.

## Settings

The global settings type `user.Settings` is edited in the admin center under *Einstellungen* and controls
self-registration, self-service password reset, allowed mail domains, default and anonymous roles and groups,
the GDPR consents shown at registration and in the profile, required contact fields and the single sign-on
via the Nago Login Service. See [Settings Management](../settings_management/).

*Nur bestehende Konten* (`SSOExistingOnly`) keeps the single sign-on from creating accounts: it signs in existing
accounts only and refuses everybody else. Turn it on, if an external directory provisions the accounts by
[SCIM](../scim_management/).

The allow list of the single sign-on (`SSOAllowList`) holds regular expressions for the mail addresses. An empty
list allows everybody, an invalid expression allows nobody. It is checked at every sign-in and at every refresh of
a single sign-on session, so narrowing the list also signs out existing users. An account which the single
sign-on creates gets the roles and groups of `DefaultSSORoles` and `DefaultSSOGroups`, not those of a
registration (`DefaultRoles`, `DefaultGroups`). Merging into an existing account keeps its roles and groups.

## Provisioned accounts and deletion mark

An account which an external directory manages by [SCIM](../scim_management/) is marked as provisioned
(`User.Provisioned`). Its name, mail address and status can only be changed in the directory, the user dialog
shows them read-only. Its way to sign in is not affected: a password stays, until the first single sign-on
replaces it. Memberships in provisioned groups belong to the directory as well.

An account may have a deletion mark (`User.DeleteAt`), which the directory sets when it deactivates the account.
The user list and the user dialog show the date; users with `nago.user.delete` change it or remove the mark there.
`DeleteDue` deletes all accounts whose mark has been reached; the SCIM module runs it once a day.

## Self-registration

If `user.Settings.SelfRegistration` is on, the login page links to `account/register`. The registration starts
with the mail address only:

1. The visitor enters the mail address and gets a link by mail (`Registration.Request`). An address which is
   already registered gets a notice which points to the login and the password reset instead, so the page does
   not tell registered addresses apart.
2. The link opens the rest of the registration on the same page: contact, password and a last step, which shows
   the data together with the consents of `user.Settings.Consents` (`Registration.Find`).
3. At the end, the account is created already verified, gets the default roles and groups and the session is
   logged in (`Registration.Complete`). The link is used up.

A link is valid for 24 hours, a new link makes the former one invalid. The links are limited per address, per
session and for the whole instance. The requests are stored in `nago.iam.user.registration` and hold only the
mail address and a salted hash of the code.

The self-registration needs a working mail delivery, because the account is only created after the link has
been opened. Instances which have been created by an older version lack the templates `RegistrationLink` and
`AlreadyRegistered` in the mail template project and send a plain text mail instead.

## UI

| Path                      | Page                                     |
|---------------------------|------------------------------------------|
| `admin/accounts`          | user list for administrators             |
| `account/profile`         | own profile                              |
| `account/profile/contact` | own contact data                         |
| `account/register`        | self-registration, also opens the link   |
| `account/confirm`         | mail confirmation                        |
| `account/password/reset`  | password reset                           |

The admin center shows the card *Konten* in the group *Nutzerverwaltung* to users with `nago.user.find_all`.

The dialog of an account assigns its roles, groups and permissions and lists the roles which it inherits by its
groups. The members of a single group or role are also edited on the page of the group or role, see
[Group Management](../group_management/) and [Role Management](../role_management/).

## Account view

The scaffold opens the dialog *Nutzerkonto* by the avatar. It shows avatar and name, the section *Konto* with
*Profil verwalten* and the switch of the color scheme, the section *Einstellungen* with the link to the admin
center (only if the user sees any card there), the sign-out and the links to the legal texts. An application with
a frame of its own shows the same dialog with `uiuser.AccountDialog(wnd, presented)`.

The sections are data with IDs (`uiuser.SectionAccount`, `SectionSettings`, `EntryProfile`, `EntryTheme`,
`EntryAdminCenter`). `cfg.AddAccountSections` changes them in every account view:

```go
cfg.AddAccountSections(func(wnd core.Window, sections []uiuser.AccountSectionModel) []uiuser.AccountSectionModel {
	sections = uiuser.InsertAccountSection(sections, uiuser.SectionAccount, uiuser.AccountSectionModel{
		ID:    "my-help",
		Title: "Hilfe",
		Entries: []uiuser.AccountEntryModel{
			{ID: "my-help-manual", View: uiuser.AccountAction(flowbiteOutline.QuestionCircle, "Handbuch", func() {
				wnd.Navigation().ForwardTo("help", nil)
			})},
		},
	})

	return uiuser.RemoveAccountEntry(sections, uiuser.EntryTheme)
})
```

The function runs on every render of the view, so keep it cheap. Several registrations run in their order, each
on the result of the former. A section without entries is not shown. [Web Push](../push_management/) uses it for
its switch.

The account view and the profile page share one model of sections: `uiuser.Section` with a `SectionID`, an optional
`Title` and `Entries` of `uiuser.Entry` with an `EntryID` and a `View`. `AccountSectionModel`, `AccountEntryModel`,
`AccountSectionID` and `AccountEntryID` are other names of the same types. `uiuser.InsertSection`,
`InsertEntry` and `RemoveEntry` work on both; an ID, which begins with `nago-`, is nago's.

## Profile page

The page `account/profile` (*Mein Profil*) consists of sections as well:

| Section                         | Entries                                                                                    |
|---------------------------------|--------------------------------------------------------------------------------------------|
| `uiuser.SectionProfile`         | `EntryProfileCard`: avatar, name, contact, roles and the edit of the contact               |
| `uiuser.SectionProfileActions`  | `EntryProfileConsent(id)` for each consent, which is not required, and `EntryProfilePassword` |

A user of a single sign-on has no actions. `cfg.AddProfileSections` changes the sections of the profile page like
`AddAccountSections` those of the account view:

```go
cfg.AddProfileSections(func(wnd core.Window, sections []uiuser.Section) []uiuser.Section {
	sections = uiuser.InsertSection(sections, uiuser.SectionProfile, uiuser.Section{
		ID:    "my-membership",
		Title: "Mitgliedschaft",
		Entries: []uiuser.Entry{
			{ID: "my-membership-state", View: ui.Text("Basis, gültig bis zum 31.12.2026")},
		},
	})

	return uiuser.InsertEntry(sections, uiuser.SectionProfileActions, uiuser.EntryProfilePassword, uiuser.Entry{
		ID:   "my-export",
		View: list.Entry().Headline("Meine Daten exportieren").Action(export),
	})
})
cfg.SetProfileWidth(ui.L880) // the page is ui.L560 wide otherwise
```

A section with a title is shown as a card with that title, its entries one below the other; a section without a
title shows its entries as they are, e.g. a view of its own without a frame. The entries of
`SectionProfileActions` stand in a list, thus an entry, which looks like nago's, is a `list.Entry`. `InsertEntry`
puts an entry after the given one, first with an empty one and last with an unknown one. The heading *Mein Profil*
stays. The function runs on every render of the page. [Tutorial: built-in IAM](/docs/examples/tutorial-26-buildin-iam/)
adds a section and an entry.

## Related

- [Tutorial: built-in IAM](/docs/examples/tutorial-26-buildin-iam/) shows the bootstrap admin, a custom
  permission and GDPR consents.
- [Tutorial: SSO](/docs/examples/tutorial-75-sso/)
- [SCIM Provisioning](../scim_management/) and [Tutorial: SCIM](/docs/examples/tutorial-123-scim/)
