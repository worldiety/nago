---
title: Token Management
---

Token Management issues API access tokens. Other applications use a token to call your REST endpoints as an
authenticated subject. Like a user, a token can carry roles, groups and permissions.

![Access tokens](tokens.webp)

## Enable

```go
tokens := std.Must(cfg.TokenManagement()) // application.TokenManagement
```

Token Management is not part of `StandardSystems`. It enables User, Group and Role Management and registers
tokens as a [ReBAC](../rebac_management/) resource. `application.TokenManagement` has the fields
`UseCases token.UseCases` and `Pages uitoken.Pages` with the paths `Tokens` and `MyTokens`.

## Protect an endpoint

Use `AuthenticateSubject` with `hapi.BearerAuth` to resolve the bearer token of a request into a subject, see
[REST APIs](../hapi_management/):

```go
hapi.Post[Request](api, hapi.Operation{Path: "/api/v1/events"}).
	Request(
		hapi.BearerAuth[Request](tokens.UseCases.AuthenticateSubject, func(dst *Request, subject auth.Subject) error {
			dst.Subject = subject
			return nil
		}),
	).
	Response(hapi.ToJSON[Request, Response](handleEvent))
```

`handleEvent` checks the permissions of `in.Subject` like any other use case. A request without an
`Authorization` header gets an anonymous subject.

## Tokens of a user

Every signed-in user can create tokens of their own with `CreateUserToken`, e.g. for a script. Such a token has no
rights of its own: it authenticates as the user, so `AuthenticateSubject` returns the subject of the user with their
current permissions, also after their roles or groups have changed. No permission is needed, because the token
cannot do anything the user cannot do anyway. The anonymous subject and tokens with rights of their own cannot create
one. A token of a user ends with its `ValidUntil` day, and the tokens of a deleted user are deleted with them.

## Use cases

| Use case              | Description                                                                          |
|-----------------------|--------------------------------------------------------------------------------------|
| `Create`              | Creates a token. The plaintext is returned once and never stored.                    |
| `CreateUserToken`     | Creates a token of the subject itself, which acts as the user. The plaintext is returned once and never stored. |
| `FindUserTokens`      | Lists the tokens of the subject itself, never those of others.                       |
| `Rotate`              | Issues a new secret for a token and keeps its settings. The old plaintext is invalid at once, also for requests which have authenticated with it before. |
| `Delete`              | Deletes a token; a subject can always delete its own tokens.                         |
| `FindAll`             | Lists the visible tokens.                                                            |
| `FindByID`            | Loads a token.                                                                       |
| `AuthenticateSubject` | Returns the subject of a plaintext token; it is invalid if the token is unknown or expired. |

`ResolveTokenRights` is deprecated, use the ReBAC API.

## Permissions

| Permission                     | Allows to                     |
|--------------------------------|-------------------------------|
| `nago.token.create`            | create tokens                 |
| `nago.token.rotate`            | rotate tokens                 |
| `nago.token.delete`            | delete tokens                 |
| `nago.token.find_all`          | list tokens                   |
| `nago.token.resolve_token_rights` | view the rights of a token |

## UI

The page `admin/iam/tokens` creates, rotates and deletes tokens. The admin center shows the card
*Access Token* in the group *Access Tokens* to users with `nago.token.find_all`. A button of the page opens the
OpenAPI documentation at `/api/doc`, if the application registers `/api/doc/spec.json`, e.g. by
[HAPI](../hapi_management/), and serves a documentation frontend with `/api/doc/index.html`.

The page `account/tokens` creates, rotates and deletes the tokens of the signed-in user. The account view shows the
entry *Access Tokens verwalten* (`uitoken.EntryMyTokens`) in the section *Konto* to every signed-in user. Remove it
with `uiuser.RemoveAccountEntry` in `cfg.AddAccountSections`, if the application has no use for it.

## Related

- [Tutorial: REST](/docs/examples/tutorial-56-rest/)
- [SCIM Provisioning](../scim_management/) creates the token of a directory with the permission
  `nago.scim.provision`.
