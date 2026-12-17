---
title: SCIM Provisioning
linkTitle: SCIM Provisioning
---

SCIM Provisioning lets an external directory such as Microsoft Entra ID or Okta manage the accounts and groups of
your application by SCIM 2.0 (RFC 7643 and RFC 7644). The directory pushes its changes and Nago only answers: an
account exists before the first login, its name, mail address and group memberships stay up to date, it is
disabled as soon as the directory revokes the access, and it is deleted after a period. Signing in is not part of
SCIM, people still use the [single sign-on](../session_management/) or their password.

![The SCIM page in the admin center](scim.webp)

## Enable

```go
import cfgscim "go.wdy.de/nago/application/scim/cfg"

provisioning := std.Must(cfgscim.Enable(cfg, cfgscim.Options{})) // cfgscim.Management
```

SCIM Provisioning is not part of `StandardSystems`. It enables User, Group, Settings, Token and
[Scheduler](../scheduler_management/) Management. `cfgscim.Management` has the fields
`UseCases scim.UseCases` (package `go.wdy.de/nago/application/scim`), `Pages cfgscim.Pages` with the path `SCIM`
and `BasePath`.

The endpoints are served below `cfgscim.DefaultBasePath`, which is `scim/v2`; `Options.BasePath` changes it. The
tenant URL for the directory is therefore `https://<your instance>/scim/v2`. The SCIM page shows it.

## Connect Microsoft Entra ID

{{% steps %}}

### Create a token

Open *Verzeichnisabgleich (SCIM)* in the admin center and click *Token erzeugen*. The token is shown only once,
*Kopieren* puts it into the clipboard. It is an ordinary [access token](../token_management/) with the permission
`nago.scim.provision`, so you revoke it under *Access Token*.

### Create the enterprise application

In Entra, create an enterprise application of your own (not from the gallery) and set the provisioning mode to
*Automatic*. Enter the tenant URL, preferably with the suffix `?aadOptscim062020`, and the token as secret token.

### Map the object ID

In the attribute mapping of the users, map `externalId` to `objectId` instead of `mailNickname`, and switch on
*Externe ID ist die Entra-Objekt-ID* on the SCIM page. The single sign-on then finds a provisioned account by the
object ID, even if its mail address differs.

### Test and start

Provision single persons with *Provision on demand*, then start the provisioning.

{{% /steps %}}

## Accounts

The directory sends a user resource, Nago maps it to an account:

| SCIM attribute                                                       | Account                                    |
|----------------------------------------------------------------------|--------------------------------------------|
| `emails` of type `work`, else the primary, else the first one, else `userName` if it is a mail address | mail address (required) |
| `name.givenName`, `name.familyName`, else `displayName`              | first and last name                        |
| `title`                                                              | position                                   |
| `organization` of the enterprise extension                           | company                                    |
| `phoneNumbers` of type `work` and `mobile`                           | phone and mobile phone                     |
| `preferredLanguage`                                                  | preferred language                         |
| `active`                                                             | account status                             |
| `externalId`                                                         | identifier of the identity provider, only with *Externe ID ist die Entra-Objekt-ID* |

The `userName` must be unique among the provisioned accounts, regardless of case. Nago keeps the resource exactly as
the directory has sent it, because the directory compares what it reads back with its own values.

### Existing accounts

An existing account is taken over like the single sign-on does: first by the identifier of the identity provider,
then by the mail address. If the account of the mail address belongs to a different identifier, the person is
refused and listed under *Nicht verknüpfte Personen* on the SCIM page, because a mail address alone must never be
enough to take over an account. A taken-over account keeps its roles, its groups and its way to sign in, including
its password, until the first single sign-on replaces it.

A new account gets the default roles and groups of the single sign-on (`DefaultSSORoles`, `DefaultSSOGroups`). If
single sign-on is configured, it is an account of the login service without a password. Otherwise it gets a random
password, which must be changed, and the person receives the verification mail.

A provisioned account is marked as such in the user dialog: its name, mail address and status can only be changed
in the directory. Its roles, its groups of Nago and its permissions are still managed in Nago.

### Deactivation and deletion

`active: false` disables the account and marks it for deletion after the period of the settings, 30 days by
default. If the directory deletes the person (`DELETE /Users/{id}`), the account is released from the directory,
disabled and marked as well, unless it already has a mark. Activating the account again removes the mark.

The user list and the user dialog show the date. Administrators with `nago.user.delete` may change it or remove the
mark; a removed mark stays removed, until the directory activates and deactivates the account again. The
scheduler job *Konten zum Löschdatum löschen* (`cfgscim.DeleteDueScheduler`, `nago.user.delete_due`) runs daily,
by default at 3 o'clock, catches up a missed run and deletes every account whose date has been reached.

## Groups

The directory creates groups of its own: a group from SCIM is always a new Nago group, which is marked as
provisioned, existing groups are not taken over. Its name and its members belong to the directory and are
read-only in Nago. Only accounts which the directory has provisioned become members, others are ignored, and so
are members which are groups: neither Entra nor Nago supports nested groups.

A group carries no permissions, but it can have [roles](../role_management/), which its members inherit. Assign
the roles to a provisioned group in Nago on the page of the group, see [Group Management](../group_management/).
If the directory deletes the group, Nago deletes it together with its memberships and roles.

## Settings

The global settings type `scim.Settings` is edited on the SCIM page:

| Setting                                  | Field                  | Description                                                                          |
|------------------------------------------|------------------------|--------------------------------------------------------------------------------------|
| *Externe ID ist die Entra-Objekt-ID*     | `ExternalIDIsObjectID` | Takes `externalId` as the identifier of the identity provider, see above.            |
| *Löschfrist in Tagen*                    | `DeletionDays`         | Days from the deactivation to the deletion, 0 means 30 (`scim.DefaultDeletionDays`). |

Whether the single sign-on creates new accounts or only signs in existing ones is a user setting: turn on
*Nur bestehende Konten* (`SSOExistingOnly`) to let the directory alone decide who has an account, see
[User Management](../user_management/#settings).

## Protocol

| Endpoint                 | Methods                          |
|--------------------------|----------------------------------|
| `/Users`, `/Users/{id}`  | `GET`, `POST`, `PUT`, `PATCH`, `DELETE` |
| `/Groups`, `/Groups/{id}`| `GET`, `POST`, `PUT`, `PATCH`, `DELETE` |
| `/ServiceProviderConfig`, `/ResourceTypes`, `/Schemas` | `GET`  |

Every request needs a bearer token with the permission `nago.scim.provision`. `PATCH` understands both dialects of
Microsoft Entra ID, with and without `aadOptscim062020`, and the one of Okta. Lists support filters and pages of at
most 200 resources. Bulk operations, sorting, ETags and password changes are not supported. The protocol layer is
the package [`go.wdy.de/nago/pkg/scim`](https://github.com/worldiety/nago/tree/main/pkg/scim), which you can
use for a SCIM service provider of your own.

{{< callout type="warning" >}}
The token is trusted like the directory itself. It takes over existing accounts by their mail address, like the
single sign-on, and may change their address afterward. Whoever holds the token can take over every account which
does not belong to another identity of the identity provider, including local administrators. Keep it like an
administrator password and delete it under *Access Token* if it leaks.
{{< /callout >}}

## Use cases

| Use case                                                                         | Description                                        |
|----------------------------------------------------------------------------------|----------------------------------------------------|
| `CreateUser`, `FindUser`, `ReplaceUser`, `PatchUser`, `DeleteUser`, `ListUsers`  | Serve `/Users`.                                    |
| `CreateGroup`, `FindGroup`, `ReplaceGroup`, `PatchGroup`, `DeleteGroup`, `ListGroups` | Serve `/Groups`.                              |
| `Counts`                                                                         | Returns the number of provisioned accounts and groups. |

`UseCases.Status` keeps the time of the last request, the persons who could not be linked and the last failures
since the start, for the SCIM page. The accounts themselves are changed by the use cases `FindProvisionable`,
`Provision`, `Unprovision`, `ScheduleDeletion` and `DeleteDue` of [User Management](../user_management/).

## Permissions

| Permission            | Allows to                                                                        |
|-----------------------|----------------------------------------------------------------------------------|
| `nago.scim.provision` | call the SCIM endpoints, meant for the token of the directory                    |
| `nago.scim.manage`    | open the SCIM page                                                               |
| `nago.user.provision` | create, update, disable and mark accounts on behalf of a directory              |

Creating a token on the SCIM page also needs `nago.token.create`, saving the settings `nago.settings.global.store`.

## UI

The page `admin/scim` shows the tenant URL and the steps to connect Entra, creates the token and edits the
settings. Its status lists the last request since the start, the number of provisioned accounts and groups, the
persons who could not be linked, the accounts marked for deletion and the last failures. The admin center shows
the card *Verzeichnisabgleich (SCIM)* in the group *Nutzerverwaltung* to users with `nago.scim.manage`.

## Related

- [Tutorial: SCIM](/docs/examples/tutorial-123-scim/)
- [User Management](../user_management/), [Group Management](../group_management/) and
  [Role Management](../role_management/)
- [Session Management](../session_management/) for the single sign-on
