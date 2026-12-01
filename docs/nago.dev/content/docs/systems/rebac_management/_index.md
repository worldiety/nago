---
title: Resource Based Access (ReBAC)
linkTitle: ReBAC
---

Nago stores who may do what as relations between entities, so-called triples: *source*, *relation*,
*target*. For example *user 42* is *member* of *role librarian*, or *group finance* has the permission
*nago.drive.put* on *drive file 7*. Global permissions are relations to the target `global` with the instance
`*`. Roles, groups, direct permissions, token rights and drive file grants are all stored in this database.
Members inherit the relations of their roles and groups, and a group which is a member of a role passes the
relations of the role on to its members. Deleting a user, a group or a role removes all of its relations.

The ReBAC database is always available. The optional ReBAC module adds an admin editor, in which
administrators grant users, roles and groups permissions on single resources of every registered type.

## Use the database

```go
rdb := std.Must(cfg.RDB()) // *rebac.DB

err := rdb.Put(rebac.Triple{
	Source:   rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(uid)},
	Relation: rebac.Relation(PermEditBook),
	Target:   rebac.Entity{Namespace: "my.app.book", Instance: rebac.Instance(bookID)},
})
```

`Contains`, `Query`, `Delete` and `DeleteByQuery` read and remove triples.

Reading never waits for a writer: `Contains`, `Resolve`, `Query` and `All` work on a snapshot of the database,
which contains every write completed before. You may therefore query or write the database while you iterate the
result of `Query` or `All`, but the loop does not see its own writes.

To show your own entities in the editor, implement `rebac.Resources` (or use `rebac.NewRepositoryResources`
for a repository) and register it with `rdb.RegisterResources`. `rdb.RegisterStaticRule` declares which
combinations of source, relation and target are allowed.

## Enable the editor

```go
import cfgrebac "go.wdy.de/nago/application/rebac/cfg"

mod := std.Must(cfgrebac.Enable(cfg)) // cfgrebac.Module
```

`cfgrebac.Module` has the fields `DB *rebac.DB`, `UseCases ucrebac.UseCases` and `Pages uirebac.Pages` with
the path `Editor`.

## Use cases

| Use case           | Description                                                        |
|--------------------|--------------------------------------------------------------------|
| `FindAllResources` | Lists all registered resource types.                               |
| `WithReBAC`        | Gives audited access to the database, used by the editor.          |

## Permissions

| Permission                     | Allows to                                 |
|--------------------------------|-------------------------------------------|
| `nago.rebac.resources.find_all`| list resource types                       |
| `nago.rebac.resources.with_db` | read and change grants in the editor      |

## UI

The admin center group *Resources and Grants* has a card per resource type, for example users, roles, groups,
drive files or AI sessions. Each opens `admin/rebac/editor?resources=<namespace>`.

## Related

- [Tutorial: resource based access](/docs/examples/tutorial-88-resource-based-access/)
- [Permission Management](../permission_management/)
