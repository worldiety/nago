---
title: Group Management
---

Group Management creates and maintains user groups. A group bundles users, for example a department, and is
used to share resources such as [secrets](../secret_management/) or drive files with all of its members. A group
carries no permissions of its own, but it can have [roles](../role_management/): its members inherit the
permissions of these roles. Members and roles are managed on the page of a group, the groups of a single user in
[User Management](../user_management/).

![Groups](groups.webp)

## Enable

```go
groups := std.Must(cfg.GroupManagement()) // application.GroupManagement
```

Group Management is always enabled, because User Management depends on it. It has the fields
`UseCases group.UseCases` and `Pages uigroup.Pages` with the paths `Groups` and `Group`.

On every start the system group `group.System` (`nago.group.system`) is created or updated. It is meant for
internal services, not for real users: for example, an SMTP server secret must be shared with it to be used
by [Mail Management](../mail_management/).

## Provisioned groups

A group which an external directory creates by [SCIM](../scim_management/) is marked as provisioned
(`Group.Provisioned`). Its name and its members belong to the directory and are read-only in Nago, and it cannot
be deleted here. Its roles belong to Nago: assign roles to a provisioned group to give its members permissions.

## Use cases

| Use case       | Description                                                                 |
|----------------|-----------------------------------------------------------------------------|
| `FindByID`     | Loads a group.                                                              |
| `FindAll`      | Lists all groups.                                                           |
| `Create`       | Creates a group.                                                            |
| `Update`       | Updates name and description; the provisioned flag stays as stored.         |
| `Upsert`       | Creates or updates a group by its ID.                                       |
| `Delete`       | Deletes a group with its memberships, its roles and all other relations.    |
| `FindMyGroups` | Lists the groups the subject is a member of.                                |

The members and the roles of a group are read and changed by use cases of User Management: `ListGroupMembers`,
`AddGroupMembers`, `RemoveGroupMembers`, `ListGroupRoles` and `UpdateGroupRoles`.

The events `group.Updated` and `group.Deleted` are published.

## Permissions

| Permission            | Allows to        |
|-----------------------|------------------|
| `nago.group.find_by_id` | view a group   |
| `nago.group.find_all` | list all groups  |
| `nago.group.create`   | create groups    |
| `nago.group.update`   | update groups    |
| `nago.group.delete`   | delete groups    |

Changing the members requires `nago.user.update_other_groups`, changing the roles `nago.user.update_other_roles`.
Adding members to a group with roles requires both, because the new members get these roles.

## UI

The page `admin/groups` lists, creates and deletes groups; provisioned groups are marked and the page refuses to
delete them. A group opens
`admin/groups/group?group=<id>`, which edits its name and description, its members and its roles. The admin
center shows the card *Gruppen* in the group *Nutzerverwaltung*.

![The page of a group with members and roles](group.webp)

## Related

- [User Management](../user_management/) assigns groups to a single user.
- [Role Management](../role_management/) shows the groups of a role.
- [SCIM Provisioning](../scim_management/) creates groups from a directory.
- [ReBAC](../rebac_management/) lists groups as a resource.
