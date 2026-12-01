---
title: Web Push
linkTitle: Web Push
---

Web Push sends notifications to the browsers of users, also while the application is closed. A click on a
notification opens a route of the application. A user subscribes a browser only by an action which the
application offers, e.g. a button. Until then, Nago registers no service worker and the browser asks for nothing.
Messages reach single users, groups and roles and are encrypted and signed with VAPID, so no third-party service
like Firebase is needed.

![The card to enable the notifications](card.webp)

## Enable

```go
import cfgpush "go.wdy.de/nago/application/push/cfg"

pushes := std.Must(cfgpush.Enable(cfg, cfgpush.Options{})) // cfgpush.Management
```

Web Push is not part of `StandardSystems`. It enables User Management and the [ReBAC](../rebac_management/)
database, creates the VAPID key at the first start and serves the service worker at `/api/nago/v1/push/sw.js`.
The key and the subscriptions are encrypted with the master key, like the sessions. If the key cannot be read
anymore, e.g. after the master key has changed, `Enable` fails instead of creating a new key, which would make
all subscriptions useless.

`cfgpush.Management` has the single field `UseCases push.UseCases` (package `go.wdy.de/nago/application/push`).

| Option           | Description                                                                                          |
|------------------|------------------------------------------------------------------------------------------------------|
| `Subject`        | Contact of the application for the push services, a `mailto:` or `https:` URL. By default, the https origin of the application; a local origin like `localhost` is left out, because the push service of Apple rejects it. |
| `KeepOnLogout`   | Keeps the subscriptions of a session at its logout. By default, a browser gets no notifications after its user has logged out. |
| `AccountSection` | Adds a switch for the notifications of the browser to the account view, see [User Management](../user_management/#account-view). |
| `AllowEndpoint`  | Replaces the allowed push services. By default, only the https endpoints of Google, Mozilla, Apple and Microsoft are accepted (`push.KnownPushService`). |
| `MaxPerUser`     | Browsers per user, 32 by default. A new subscription removes the oldest one.                         |
| `Client`         | Replaces the HTTP client which posts to the push services; the default one times out after 30 seconds. |

## Offer the notifications

Package `go.wdy.de/nago/application/push/ui` (`uipush`) has two views. Only their actions let the browser ask the
user for the permission:

- `uipush.Card(wnd)` explains the state of the browser and offers to enable, disable and try the notifications.
- `uipush.Toggle(wnd)` is a compact switch, e.g. for a settings page.

Both show nothing, if Web Push is not enabled. They tell the user, why notifications are not possible: the
browser cannot receive them, the user has blocked them, the user is not signed in, or the device requires an
installed web app. If the push service of the device does not answer, the card tells so after 30 seconds instead
of waiting. For a view of your own, use `uipush.ReadState`, `Subscribe` and `Unsubscribe`.

Web Push needs a secure context, i.e. https or `localhost`. Safari on iPhone and iPad receives notifications only
for an installed web app: *Share* and *Add to Home Screen*. Set an icon with `cfg.SetManifestIcon` for the home
screen and the notifications.

## Send a message

```go
report, err := pushes.UseCases.Send(subject, push.ToGroup("sales"), push.Message{
	Title:  "New order 42",
	Body:   "A customer is waiting for your answer.",
	Tag:    "order-42",
	Route:  "order",
	Values: core.Values{"id": "42"},
})
```

`Send` needs the permission `nago.push.send` and reaches `push.ToUser`, `push.ToGroup`, `push.ToRole` or a
`push.Recipients` with all three. A user who is included more than once gets the message once, and the members of
a role include the members of the groups which have the role. Disabled and deleted users are left out. A
background job sends as `user.SU()`.

| Field             | Description                                                                                      |
|-------------------|--------------------------------------------------------------------------------------------------|
| `Title`           | required                                                                                         |
| `Body`, `Icon`    | text and icon; without an icon, the manifest icon of the application is shown                   |
| `Tag`             | a newer notification with the same tag replaces an older one on the device                      |
| `Route`, `Values` | opened by a click on the notification, in an open window of the application or in a new one; the start page by default |
| `TTL`             | how long the push service keeps the message for an offline device, 24 hours by default; a negative value reaches only devices which are online |
| `Urgency`         | normal by default                                                                                |

`Send` blocks until all push services have answered. The `push.Report` counts the users and the subscriptions
which were sent, removed or failed. A subscription which a push service does not know anymore is deleted. A
message must fit into about 4 KB; `PayloadSize` tells the size before sending, e.g. to reject a message before
the commit of a transaction.

## Use cases

| Use case                                   | Description                                                                 |
|--------------------------------------------|-----------------------------------------------------------------------------|
| `Send`                                     | Sends a message to users, groups and roles.                                 |
| `SendToMe`                                 | Sends a message to all browsers of the subject; needs no permission, but a user. |
| `PayloadSize`                              | Returns the bytes which `Send` would encrypt for a message.                 |
| `Register`, `Unregister`, `IsRegistered`   | Store, delete and check the subscription of a browser for the subject.      |
| `FindMySubscriptions`, `DeleteMySubscription` | List and delete the browsers of the subject.                             |
| `PublicKey`                                | Returns the public VAPID key, which a browser needs to subscribe.           |

The subscriptions of a deleted user are removed, those of a session at its logout, unless `KeepOnLogout` is set.

## Permissions

| Permission       | Allows to                                             |
|------------------|-------------------------------------------------------|
| `nago.push.send` | send notifications to any users, groups and roles    |

## UI

Web Push has no admin page. `uipush.Card` and `uipush.Toggle` are placed by the application, `AccountSection`
adds the switch *Notifications on this device* to the account view.

## Related

- [Tutorial: web push](/docs/examples/tutorial-122-web-push/)
- [User Management](../user_management/#account-view) for the account view
