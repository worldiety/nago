---
title: Session Management
---

Session Management handles login, logout and the authentication state of a client. A session is identified by
an http-only cookie and survives tabs and restarts of the device. A login is valid for 90 days. It supports login
with mail and password and single sign-on through the Nago Login Service (NLS).

![Login page](login.webp)

## Enable

```go
std.Must(cfg.Authentication())
// or
sessions := std.Must(cfg.SessionManagement()) // application.SessionManagement
```

Session Management is mandatory: the application panics at startup if it cannot be enabled. It enables
[Permission](../permission_management/), [Admin](../admin_management/), [Mail](../mail_management/),
[User](../user_management/) and [Settings](../settings_management/) Management, and through them
[Role](../role_management/), [Group](../group_management/), [Secret](../secret_management/),
[Template](../template_management/) and [Image](../image_management/) Management.

`application.SessionManagement` has the fields `UseCases session.UseCases` and `Pages uisession.Pages` with
the paths `Login`, `Logout` and `Authentication`.

## Use cases

| Use case              | Description                                                                  |
|-----------------------|------------------------------------------------------------------------------|
| `FindSessionByID`     | Loads a persisted session.                                                   |
| `FindUserSessionByID` | Returns a session without necessarily persisting it, e.g. for anonymous users. |
| `Login`               | Authenticates a session with mail and password.                              |
| `LoginUser`           | Marks a session as authenticated for a user ID, without any checks.         |
| `Logout`              | Logs a session out.                                                          |
| `Clear`               | Removes all sessions, only for fixing session problems.                      |
| `StartNLSFlow`        | Starts a single sign-on flow and returns the URL of the Nago Login Service.  |
| `StartNLSFlowTo`      | Like `StartNLSFlow`, but leads to the given page of the application after the sign-in. |
| `ExchangeNLS`         | Completes the single sign-on flow.                                           |

After a successful login and after each successful single sign-on refresh, the event `session.Authenticated` is
published. After a logout, also by a failed single sign-on refresh, `session.LoggedOut` is published, and the open
windows of the session show the application as logged out at once, e.g. after a logout in another tab.

## Return after the sign-in

The login button of the [scaffold](/docs/concepts/navigation/#decorators-and-the-scaffold) leads back to the page, on
which the user has been. A page, which needs a user, sends an anonymous one to the login on its own and gets them back
with the same parameters, also after a single sign-on:

```go
pages, _ := core.FromContext[uisession.Pages](wnd.Context(), "")
wnd.Navigation().ForwardTo(pages.Login, uisession.ReturnTo(wnd.Path(), wnd.Values()))
```

The target is always a page of the application and never another address, because anyone can write the address of the
login page. The page must not act on its parameters without asking the user. Without a target, the sign-in leads to
the start page.

`uisession.Login` implements the return, hence it also works on a login page of the application itself, which passes
the use case `StartNLSFlowTo` to it.

## Permissions

Session Management declares no permissions.

## Configuration

- Sessions are stored encrypted with the master key, see [Backup Management](../backup_management/).
- The session cookie is `HttpOnly` and `SameSite=Lax`. It is `Secure` and carries the prefix `__Host-` for
  requests which come through https, directly or through a reverse proxy, see
  [Deployment](/docs/concepts/deployment/#session-cookie); `NO_SSL` overrides this.
- The login page offers registration and password reset depending on the user settings
  (`SelfRegistration`, `SelfPasswordReset`), see [User Management](../user_management/).
- Single sign-on is configured in the same settings (`SSONLSServer` and related fields). It finds the account of
  a person first by the identifier of the identity provider, then by the mail address, and creates a missing
  account, unless *Nur bestehende Konten* (`SSOExistingOnly`) is on. Then it only signs in existing accounts,
  for example those which a directory provisions by [SCIM](../scim_management/).

## Single sign-on

`StartNLSFlow` binds a nonce to the session which starts the sign-in. The nonce is valid once, for ten minutes
(`session.NLSNonceLifetime`) and only for that session, so nobody can start a sign-in and let another person
complete it.

A single sign-on session is refreshed every five minutes in the background, so a window never waits for the login
service. The refresh reads the current data of the person and checks the allow list (`SSOAllowList`) again, so a
narrowed list also signs out existing sessions. If the login service rejects the token, the session is logged out.
If the login service is not available, the session survives for an hour after its last successful refresh and is
logged out afterward. A single sign-on session expires 90 days after the sign-in like any other session.

## Security

- The session of a request is read anew on every access. A login or logout, also a login as another user in the
  same browser, is visible at once to HTTP handlers of `cfg.HandleFuncSubject`.
- A response issues a new session cookie only for a `GET` or `HEAD` request which is not a cross-site navigation.
  Such a request may lack the cookie only because of `SameSite`, e.g. the `POST` of an identity provider, and a
  new cookie would replace the session of the user. The wire issues a missing cookie instead.
- Over https, only the `__Host-` cookie counts, which an application on a sibling subdomain can neither set nor
  overwrite. A plain cookie of an older version is taken over once, if it is the only one and its session is
  logged in.
- A window belongs to the session which created it. Another session cannot connect to it, even if it knows its
  ID, and the download and share links of a window work only for its session and its user, see
  [Deployment](/docs/concepts/deployment/#windows-links-and-uploads).
- Session and window IDs are never logged in clear, only a short fingerprint.

## Pages in a frame of another site

A browser drops the session cookie (`SameSite=Lax`) in a frame of another site, so such a page can neither
download nor connect again without loading anew. `cfg.EmbeddablePages("e/*")` gives the pages of these paths,
written like the paths of `cfg.RootView`, a cookie of their own there: `SameSite=None; Secure; Partitioned`, with
the prefix `__Host-` over https. It only counts within the embedding site, and each embedding site has a session of
its own, which never has a user: `Login`, `LoginUser` and `StartNLSFlow` fail with `session.ErrEmbedded`, so no
other site can show the page of a logged-in user and trick the user into clicks. The navigation of such a frame to
any other page issues no cookie; once issued, the cookie is sent for every page of the application in a frame of
that site. A request with both cookies uses the plain one. The cookie is issued over https and http://localhost
only, never with `NO_SSL=true`.

## UI

| Path                         | Page                          |
|------------------------------|-------------------------------|
| `account/login`              | login                         |
| `account/logout`             | logout                        |
| `account/nls/authentication` | callback of the SSO flow      |

## Related

- [Tutorial: built-in IAM](/docs/examples/tutorial-26-buildin-iam/)
- [Tutorial: SSO](/docs/examples/tutorial-75-sso/)
