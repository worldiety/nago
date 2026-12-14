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
`UseCases token.UseCases` and `Pages uitoken.Pages` with the paths `Tokens`, `MyTokens` and `Authorize`.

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

A user with the permission `nago.token.create_own` (`token.PermCreateUserToken`) manages tokens of their own: they
create them with `CreateUserToken`, e.g. for a script, list, rotate and delete them, and allow clients to get one, see
[below](#authorize-a-client-in-the-browser). Such a token has no rights of its own: it authenticates as the user, so
`AuthenticateSubject` returns the subject of the user with their current permissions, also after their roles or
groups have changed, and none, once the user is disabled or deleted. The permission is an opt-in of the application,
because such a token needs no sign-in, thus also no single sign-on and no second factor. The anonymous subject and
tokens with rights of their own cannot create one.

Like a token with rights of its own, a token of a user is no longer valid from its `ValidUntil` day on; a day before
tomorrow is rejected. Only the user rotates their token, because the rotation shows the new plaintext; an
administrator may delete it. The tokens of a deleted user are deleted with them. The tokens of a user, who loses the
permission, no longer authenticate, hence taking the permission away cuts off every script and client of the user at
once. The user does not see them any more either. They work again, if the user gets the permission back.

## Authorize a client in the browser

A client, e.g. a desktop application or a command line tool, gets a token of the user without a password and without
the user copying the token. `TokenManagement` registers the page and the endpoint for it:

1. The client creates a random *secret*, e.g. 32 bytes as base64url without padding. A secret has 43 to 128
   characters of `A-Z a-z 0-9 - . _ ~`.
2. The client calculates the *nonce*: the SHA-256 of the characters of the secret as base64url without padding. This
   is the method `S256` of PKCE (RFC 7636).
3. The client opens `/account/tokens/authorize?nonce=<nonce>&name=<name>` in the browser. `name` becomes the name
   of the token, at most 64 characters of it. Without one, the token is called *Anwendung ohne Namen*.
4. The user signs in, if necessary, also by single sign-on, and comes back to the page. They choose the day, on which
   the access ends, and allow or deny it. The proposal is today in three months, the latest today in a year.
5. Meanwhile, the client polls `POST /api/nago/v1/token/poll` with `{"secret":"<secret>"}`, e.g. every two seconds.

| Status | Body                                                                  | Meaning                                |
|--------|-----------------------------------------------------------------------|----------------------------------------|
| 202    | `{"status":"pending"}`                                                | no answer yet, poll again              |
| 200    | `{"status":"approved","token":"…","validUntil":"2027-03-14","user":{"name":"…","email":"…"}}` | the bearer token and its account, returned only once |
| 403    | `{"status":"denied"}`                                                 | the user refused, or the account has been disabled or lost the permission meanwhile, returned only once |
| 400    | text                                                                  | the request or the secret is malformed |

The answer of the user waits ten minutes for the client and is only kept in memory, so it does not survive a restart.
The client gives up polling after that time, because an unknown, an expired and a redeemed secret are *pending* as
well. The token is created when the client redeems it, hence no unused token is left, if the client has given up. It
is no longer valid from the day `validUntil` on. If several instances serve the application, the browser and the client
must reach the same one, otherwise the client never gets an answer.

The client shows the account, e.g. *connected as alice@example.com*: the browser may be signed in to another account
than the user expects, and any user with the permission, who knows the nonce, may have answered first.

```sh
host=http://localhost:3000
base64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
secret=$(openssl rand 32 | base64url)
nonce=$(printf %s "$secret" | openssl dgst -sha256 -binary | base64url)

open "$host/account/tokens/authorize?nonce=$nonce&name=My%20Script" # xdg-open on linux
printf '{"secret":"%s"}' "$secret" | curl --data @- "$host/api/nago/v1/token/poll"
```

The address of the page ends up in the history of the browser and in the logs of proxies. Whoever reads the nonce
there cannot redeem the token, because only the client knows the secret. Therefore, a client never puts the secret
into an address, a log or an argument of a process.

The page cannot verify the name of the client. Anyone can send a link to the page to a user and get a token, if the
user allows it, like with any flow, in which the client and the browser are not connected (RFC 8628, 5.4). Thus the
page tells the user to allow only what they have just started on their own. Grant `nago.token.create_own` only to
users, who need it, and take it away, if a user has fallen for such a link.

As soon as a client has got its token, the user gets a mail with the name of the client, the end of the access and a
link to their tokens, so that they notice a token, which they did not want, and delete it. The mail is the template
`ClientAuthorized` of the mail template project. Instances created by an older version have no such template and send
a plain text mail instead. An application without the mail management sends nothing. `RedeemSecret` publishes the event
`token.ClientAuthorized` for it, to which the application can subscribe as well. A token, which a user creates on
their own, causes neither an event nor a mail.

## Use cases

| Use case              | Description                                                                          |
|-----------------------|--------------------------------------------------------------------------------------|
| `Create`              | Creates a token. The plaintext is returned once and never stored.                    |
| `CreateUserToken`     | Creates a token of the subject itself, which acts as the user, with `nago.token.create_own`. The plaintext is returned once and never stored. |
| `FindUserTokens`      | Lists the tokens of the subject itself, never those of others, with `nago.token.create_own`. |
| `ApproveNonce`        | Allows a client to redeem a token of the subject, with `nago.token.create_own`.      |
| `DenyNonce`           | Refuses the request of a client, with `nago.token.create_own`.                       |
| `RedeemSecret`        | Returns the answer of the user to the client once, creates the token and publishes `ClientAuthorized`. |
| `Rotate`              | Issues a new secret for a token and keeps its settings. The old plaintext is invalid at once, also for requests which have authenticated with it before. A token of a user only that user rotates, with `nago.token.create_own`. |
| `Delete`              | Deletes a token; a subject can always delete its own tokens.                         |
| `FindAll`             | Lists the visible tokens.                                                            |
| `FindByID`            | Loads a token.                                                                       |
| `AuthenticateSubject` | Returns the subject of a plaintext token; it is invalid if the token is unknown or expired or if its user has no `nago.token.create_own`. |

`ResolveTokenRights` is deprecated, use the ReBAC API.

## Permissions

| Permission                     | Allows to                     |
|--------------------------------|-------------------------------|
| `nago.token.create`            | create tokens                 |
| `nago.token.create_own`        | use, create, list and rotate tokens of their own, which act as the user, and allow clients to get one |
| `nago.token.rotate`            | rotate tokens, except those of users |
| `nago.token.delete`            | delete tokens                 |
| `nago.token.find_all`          | list tokens                   |
| `nago.token.resolve_token_rights` | view the rights of a token |

## UI

The page `admin/iam/tokens` creates, rotates and deletes tokens. The admin center shows the card
*Access Token* in the group *Access Tokens* to users with `nago.token.find_all`. A button of the page opens the
OpenAPI documentation at `/api/doc`, if the application registers `/api/doc/spec.json`, e.g. by
[HAPI](../hapi_management/), and serves a documentation frontend with `/api/doc/index.html`.

The page `account/tokens` creates, rotates and deletes the tokens of the signed-in user with `nago.token.create_own`.
The [profile page](../user_management/#profile-page) leads there: it shows the section *Access Tokens*
(`uitoken.SectionMyTokens`) with the entry *Access Tokens verwalten* (`uitoken.EntryMyTokens`) to every user with that
permission. An application removes it like any other entry:

```go
cfg.AddProfileSections(func(wnd core.Window, sections []uiuser.Section) []uiuser.Section {
	return uiuser.RemoveEntry(sections, uitoken.EntryMyTokens)
})
```

The call must come after `cfg.TokenManagement()`, because the functions run in the order of their registration.

The page `account/tokens/authorize` asks the user, whether a client may get a token, see
[above](#authorize-a-client-in-the-browser). An application, which has a page of its own at one of both paths before it
calls `cfg.TokenManagement()`, keeps it.

## Related

- [Tutorial: REST](/docs/examples/tutorial-56-rest/)
- [SCIM Provisioning](../scim_management/) creates the token of a directory with the permission
  `nago.scim.provision`.
