---
title: Secret Management
---

Secret Management stores credentials such as passwords, API tokens and server configurations in an encrypted
vault. A secret belongs to its owners and can be shared with groups. Other systems look up their credentials
here: [Mail](../mail_management/) uses SMTP secrets, [AI](../ai_management/), [SMS](../sms_management/) and
[Chatbot](../chatbot_management/) use the secrets of their providers.

![The vault](vault.webp)

## Enable

```go
secrets := std.Must(cfg.SecretManagement()) // application.SecretManagement
```

Secret Management is always enabled, because Mail Management depends on it. It enables User and Group
Management and loads the master key. The vault is encrypted with this key, see
[Backup Management](../backup_management/).

`application.SecretManagement` has the fields `UseCases secret.UseCases` and `Pages uisecret.Pages` with the
paths `Vault`, `CreateSecret` and `EditSecret`.

## Sharing with the system

Systems which run in the background read secrets as the system user from the group *System*
(`group.System`). To let a system use a secret, share the secret with that group.

A new secret can be shared at once, so it is never stored half way:

```go
id, err := secrets.UseCases.CreateSecret(subject, secret.SMTP{Name: "Mail", Host: "smtp.example.com", Port: 587},
	secret.CreateOptions{Groups: []group.ID{group.System}})
```

Sharing needs `nago.secret.groups.update` and works only for groups of which the subject is a member, further
owners need `nago.secret.owners.update`.

## Write-only values

A password or token is write-only: once stored, it is never shown in a user interface or sent to the browser
again. The edit page says that a value is stored; leaving the field empty keeps it. The passwords and tokens of
SMTP, Anthropic, OpenAI, Azure OpenAI, Ollama, gollama, Mattermost and Spryng are write-only.

If a field of the address changes, e.g. the host of an SMTP server, the stored write-only values are dropped,
unless they are entered again. Otherwise, anyone who may edit a secret could send its token to a server of their
own.

## Custom secret types

A secret type is a struct which implements `secret.Credentials` and is registered as an enum variant. Its
exported fields become the form fields:

```go
type MyAPI struct {
	_       struct{} `credentialName:"My API" credentialDescription:"Access to my API."`
	Name    string
	BaseURL string `credentialAddress:"true"`
	Token   string `style:"secret" credentialWriteOnly:"true"`
}

func (MyAPI) Credentials() bool    { return true }
func (m MyAPI) GetName() string    { return m.Name }
func (m MyAPI) IsZero() bool       { return m == MyAPI{} }

var _ = enum.Variant[secret.Credentials, MyAPI]()
```

The tag of the blank field can also set `credentialLogo` (an image URL) and `credentialHidden:"true"`. A string
field with `credentialWriteOnly:"true"` is write-only, a field with `credentialAddress:"true"` is part of the
address. `secret.WithoutWriteOnly` returns a copy without the write-only values, use it before you show
credentials in a view of your own. Find the best matching secret of a type with the use case `Match`.

## Keys and values

`secret.KeyValues` is a secret whose fields its owner defines at any time, in sections, each with a kind (text,
multi-line text, integer, boolean, URL) and a protection: visible, concealed (masked, but readable by programs) or
write-only. It is meant for the connections of programs of the scripting subset `pkg/gostrict`, which send HTTP
requests over named connections instead of free URLs. Some keys have a fixed meaning for a connection:

| Key                                                    | Meaning                                                 |
|--------------------------------------------------------|---------------------------------------------------------|
| `BASE_URL`                                             | address of the connection; a change drops the write-only values |
| `HEADER_BEARER_AUTH`                                   | token of an `Authorization: Bearer` header              |
| `HEADER_BASIC_AUTH_USER`, `HEADER_BASIC_AUTH_PASSWORD` | user and password of an `Authorization: Basic` header   |
| `HEADER_<NAME>`                                        | a header, e.g. `HEADER_X_API_KEY` sets `X-Api-Key`      |
| `QUERY_<name>`                                         | a query parameter                                       |

A program never sees these keys; the host adds them to the request outside of the program. Import
`go.wdy.de/nago/application/secret/gostrictnet` to offer the type *Schlüssel und Werte* in the vault.
`gostrictnet.Resolver(sysUser, secrets.UseCases.FindGroupSecrets)` resolves a connection by the exact name of such
a secret, which is shared with the group *System*. `uisecret.KeyValuesEditor` and `uisecret.KeyValuesDetails`
show the fields like a password manager and can be reused by an application with a secret store of its own.

## Use cases

| Use case               | Description                                                                   |
|------------------------|-------------------------------------------------------------------------------|
| `FindMySecrets`        | Lists the secrets the subject owns or which are shared with its groups.       |
| `FindMySecretByID`     | Loads an accessible secret.                                                   |
| `CreateSecret`         | Creates a secret owned by the subject, optionally shared with groups and further owners at once. |
| `UpdateMyCredentials`  | Replaces the credentials of an accessible secret; empty write-only fields keep their values, unless the address changes. |
| `UpdateMySecretGroups` | Sets the groups a secret is shared with.                                      |
| `UpdateMySecretOwners` | Changes the owners of a secret.                                               |
| `DeleteMySecretByID`   | Deletes an accessible secret.                                                 |
| `FindGroupSecrets`     | Lists all secrets of a group the subject belongs to.                          |
| `Match`                | Finds the best accessible secret of a credentials type.                       |

Owners and group members have full access; there is no read-only sharing.

## Permissions

| Permission                       | Allows to                         |
|----------------------------------|-----------------------------------|
| `nago.secret.find_my_secrets`    | list own and shared secrets       |
| `nago.secret.create`             | create secrets                    |
| `nago.secret.credentials.update` | update credentials                |
| `nago.secret.groups.update`      | share secrets with groups         |
| `nago.secret.owners.update`      | change owners                     |
| `nago.secret.delete`             | delete secrets                    |

## UI

`admin/secret/vault` lists every accessible secret once and tells in its row with whom it is shared. A search
and a group filter narrow the list. `admin/secret/create` offers the available secret types, and choosing one
opens a draft, which is stored only on saving. `admin/secret/edit` edits a secret; its card *Wer hat Zugriff?*
shares it with groups and persons and explains that there is exactly one secret, which all of them can read,
change and delete. The admin center shows the card *Tresor und Geheimnisverwaltung* in the group
*Tresor & Fremdsysteme*.

![Creating a secret](create.webp)
