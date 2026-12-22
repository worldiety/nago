---
title: SMS Management
---

SMS Management sends text messages through an SMS provider, currently Spryng. Messages are queued and sent in the
background. Administrators see the queue and can send a test SMS.

![Send a test SMS](send.webp)

## Enable

```go
import cfgsms "go.wdy.de/nago/application/sms/cfg"

smsMgmt := std.Must(cfgsms.Enable(cfg)) // cfgsms.Management
```

SMS Management enables [Secret Management](../secret_management/). `cfgsms.Management` has the fields
`UseCases sms.UseCases` and `Pages uisms.Pages` with the paths `Queue` and `Send`.

## Configure a provider

Create a secret of the type *Spryng SMS* with the API token in the vault and share it with the group
*System*. If several providers exist, `ProviderHint` selects one by ID or name. Without a match, the first one in the
order of the names is used.

## Send an SMS

```go
recipient := std.Must(message.NewMSISDN("+49 170 1234567"))
id, err := smsMgmt.UseCases.Send(subject, message.SendRequested{
	Recipient:  recipient,
	Originator: "MyApp",
	Body:       "Your appointment is tomorrow at 10:00.",
	ValidFor:   12 * time.Hour, // optional, 24 hours by default
}, sms.SendOptions{})
if err != nil {
	return err
}
```

The originator has at most 11 alphanumeric characters or 14 digits. A longer one is not shortened, but the message
fails. Publishing a `message.SendRequested` on the event bus sends it as the system user.

`Send` only queues the message and returns its ID, so it neither waits for the provider nor reports whether the
message has been accepted. That is found in the `Status` of the stored message and in the queue:

| Status        | Description                                                                                  |
|---------------|----------------------------------------------------------------------------------------------|
| `queued`      | Waits for its first or next attempt, e.g. because the provider is not reachable or missing.  |
| `unconfirmed` | Has been handed over, but the outcome is unknown, e.g. after a timeout or a crash. Nago asks the provider for it, before it sends the message again. |
| `sent`        | Has been accepted by the provider. That does not tell that it has reached the recipient.     |
| `failed`      | Is not sent anymore: the provider has rejected it, e.g. because of an invalid number or token, or it has expired. `LastError` tells the reason. |

The time between the attempts grows from a minute to an hour. After `ValidFor`, a waiting message fails, because a
late one may be misleading. Sent messages are removed after 7 days, failed ones after 30 days.

With `SendOptions.NoQueue`, `Send` makes a single attempt, waits for its outcome and returns the error. If that matches
neither `provider.ErrRejected` nor `provider.ErrNotSent`, it is unknown whether the message has been accepted, so do not
just send it again.

## Use cases

| Use case            | Description                                                  |
|---------------------|--------------------------------------------------------------|
| `Send`              | Queues an SMS or sends it at once.                           |
| `FindAllMessageIDs` | Lists the stored messages (queue and history).               |
| `FindMessageByID`   | Loads a stored message.                                      |
| `DeleteMessageByID` | Deletes a stored message.                                    |
| `ReloadProvider`    | Rebuilds the providers from the vault, also done automatically. |

## Permissions

| Permission                          | Allows to               |
|-------------------------------------|-------------------------|
| `nago.sms.provider.send`            | send SMS                |
| `nago.sms.provider.find_all_idents` | list stored messages    |
| `nago.sms.provider.find_by_id`      | view a stored message   |
| `nago.sms.provider.delete_by_id`    | delete stored messages  |
| `nago.sms.provider.reload`          | reload the providers    |

## UI

`admin/sms/queue` shows the stored messages and why they wait or have failed, `admin/sms/send` sends a test SMS. The admin center shows them in
the group *SMS* as *Maintenance* and *Send SMS*.

## Related

- [Tutorial: SMS](/docs/examples/tutorial-81-sms/)
- [Chatbot Management](../chatbot_management/) sends chat messages in the same way.
