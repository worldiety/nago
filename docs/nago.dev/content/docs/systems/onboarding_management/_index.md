---
title: Onboarding
---

Onboarding sets up the first account of an empty instance. As long as the instance has no user at all, every
page shows the setup instead. The visitor proves to own the configured mail address with a code, which is sent
to it, and then creates the first account: either with a password or as an account of the Nago Login Service
(single sign-on). The account is verified, gets the configured roles, groups and permissions, and the session
is logged in. A provisioning system like the wdyhub passes the address to the process, so a new instance needs
no bootstrap admin and no default password.

![The setup, while no address of the first user has been configured](setup.webp)

## Enable

```go
import cfgonboarding "go.wdy.de/nago/application/onboarding/cfg"

onboarding := std.Must(cfgonboarding.Enable(cfg, cfgonboarding.Options{
	Roles: []role.ID{adminRole},
})) // cfgonboarding.Management
```

Onboarding is not part of `StandardSystems`. It enables User, Session, Mail, Secret and Settings Management.
`cfgonboarding.Management` has the fields `UseCases onboarding.UseCases` (package
`go.wdy.de/nago/application/onboarding`) and `Pages uionboarding.Pages` with the path `Setup`, which is
`onboarding/setup`.

{{< callout type="warning" >}}
Do not enable the [bootstrap admin](../user_management/#bootstrap-admin) together with the onboarding. The
bootstrap admin is a user, so the setup never shows.
{{< /callout >}}

### Mail address of the first user

`Options.Email` sets the address in code. Without it, the address is read from the environment:
`INITIAL_USER_EMAIL` first, then `HUB_ONBOARDING_MAIL`, which the wdyhub sets. `Options.EmailEnv` names another
variable, which is then the only one read. `onboarding.EmailFromEnv(env)` reads the address the same way, for
applications which need it outside of the setup.

```bash
INITIAL_USER_EMAIL=me@example.com ./myapp
```

The address is never shown in clear on the public page: the setup shows it masked, like `m***@example.com`.

### Options

| Option                                    | Description                                                                                      |
|-------------------------------------------|--------------------------------------------------------------------------------------------------|
| `Roles`, `Groups`, `Permissions`          | Assigned to the first user.                                                                      |
| `ConfigurePermissions`                    | Runs after the assignment. An error aborts the setup and removes the user again.                 |
| `Page`                                    | Replaces the setup page; build it on the `*uionboarding.Flow`, which binds the use cases to the window. |
| `Scaffold`                                | Renders the setup within the decorator of the application. By default, it stands alone like the login page. |
| `Exempt`                                  | Routes which are shown while the setup is pending, e.g. a legal notice.                          |
| `Legal`                                   | Replaces the links to the legal notice and the privacy policy below the card, which come from the [theme settings](../theme_management/) otherwise. |
| `Deliver`                                 | Replaces the mail with the code, e.g. by a log line during development.                          |
| `Delivery`, `CodeStatus`                  | Replace the check whether the code can be sent and the status of the sent code.                 |
| `CodeLifetime`, `ResendCooldown`, `MaxAttempts` | 15 minutes, 1 minute and 5 wrong codes by default.                                         |
| `NLSServer`                               | The login service which the setup offers, `https://login.worldiety.nago.app` by default.        |
| `DisableSSO`                              | Offers no single sign-on, the first user always gets a password.                                |

## The setup

{{% steps %}}

### Check

Before a code is requested, the page checks whether the setup is possible. Without a valid address, or without
a way to send the code, it shows *Setup not possible yet* with the reasons and, collapsible, hints for the
operators with the names of the environment variables. *Check again* reads the state anew.

### Code

The visitor starts the setup and gets a six-digit code by mail. The code is valid for 15 minutes, a new one can
be requested after a minute, at most ten per hour, and five wrong codes make it invalid. The page shows what has
become of the mail: queued, accepted, retrying, failed or written to the log. A code confirms only the session in
which it is entered, which then has one hour to finish.

### Sign-in method

If the setup offers the single sign-on, the visitor chooses between *With the Nago login (SSO)* and *With mail and
password*. A login service which the [user settings](../user_management/#settings) contain already takes
precedence over `NLSServer`.

### Account

With a password, the visitor enters first name, last name and password. With the single sign-on, the visitor
decides who else may sign in by it: only the first user, everyone of the domain of its address (not offered for
public mail providers), selected addresses and domains, or everyone of the login service. The setup creates the
account, stores the login service and an allow list in the user settings and opens the login service.

{{% /steps %}}

Until the first user has signed in by the login service, the allow list contains only its address. The first
sign-in by the login service (not by password) applies the chosen allow list, unless an administrator has changed
the list meanwhile. Other persons who sign in for the first time get an account with the default roles and groups
of the single sign-on, which are empty on a new instance.

As soon as any user exists, the setup ends for good. `onboarding.Completed` is published after the first user has
been created.

### Sending the code

By default, the code is sent by the [Mail Management](../mail_management/) with the template `OnboardingCode`
of the system mail project; instances created by an older version lack it and send a plain text mail. The code
can be sent if an SMTP secret is shared with the group *System*, or if the instance is enrolled at the
[Nago Mail Service](../mail_management/#nago-mail-service) or may try a token exchange with it. Since an SMTP
secret can only be stored by a user, a new instance usually sends the code by the mail service. Without any way,
requesting a code fails with `onboarding.ErrNoDelivery`, and the application logs an error at startup.

During development, pass a `Deliver` function which logs the code, as the tutorial does.

## Use cases

| Use case                       | Description                                                                            |
|--------------------------------|----------------------------------------------------------------------------------------|
| `State`                        | Tells whether the setup is pending, the address, a problem, the offered login service and whether the code can be sent. |
| `RequestCode`                  | Sends a new code to the address; a former code becomes invalid.                         |
| `CurrentCode`, `CodeStatus`    | Return the code which has been sent last and what has become of its mail.               |
| `VerifyCode`, `Verified`, `Reset` | Confirm a session by the code, tell whether it is confirmed, forget the confirmation. |
| `Complete`                     | Creates the first user with a password for a confirmed session and logs the session in. |
| `CompleteWithSSO`              | Creates the first user without a password, configures the single sign-on and returns the address of the login service. |
| `ApplySSOAccess`               | Applies the chosen allow list after the first user has signed in by the login service. |

The use cases take no subject, because there is no user yet. Those which act for a window take its session ID.

## Permissions

Onboarding declares no permissions. Its use cases work only as long as the instance has no user.

## UI

| Path               | Page                                                     |
|--------------------|----------------------------------------------------------|
| `onboarding/setup` | the setup; every other route shows it, too, while it is pending |

The internal routes of the legal texts of the theme settings and of `Legal` are always exempt. The setup has no
admin card.

## Related

- [Tutorial: onboarding](/docs/examples/tutorial-114-onboarding/)
- [User Management](../user_management/) and [Session Management](../session_management/) for the single
  sign-on
- [Deployment](/docs/concepts/deployment/#environment-variables) lists the environment variables.
