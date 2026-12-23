---
title: Configuration and Deployment
linkTitle: Deployment
weight: 9
---

## Build

A Nago application is a regular Go program. `go build` produces a single executable which contains the server,
the embedded frontend and all assets. Nago uses no cgo, so you can cross-compile, e.g. for a Linux server:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o myapp .
```

At runtime the binary needs nothing but a writable [data directory](../persistence/#the-data-directory).

## Environment variables

Nago reads the following variables at startup. `application.Configure` also loads a `.env` file from the working
directory, if present; variables which are already set in the environment take precedence.

| Variable                 | Default                    | Purpose                                                                                     |
|--------------------------|----------------------------|---------------------------------------------------------------------------------------------|
| `HOST`                   | `localhost`                | address the server binds to; use `0.0.0.0` in containers or behind a reverse proxy on another host |
| `PORT`                   | `3000`                     | port of the HTTP server                                                                     |
| `HOSTNAME`               | taken from the first request | public DNS name; Nago uses `https://<HOSTNAME>` to generate absolute links, e.g. in mails  |
| `STATE_DIRECTORY`        | `~/.nago/<application ID>` | data directory, set by systemd for services with `StateDirectory=`                          |
| `NAGO_MASTER_KEY`        | generated file             | hex-encoded 32 byte key to encrypt sensitive data, see [Master key](#master-key)            |
| `NO_SSL`                 | not set                    | `true` never marks the session cookie as secure, `false` always does; not set, the request decides, see [Session cookie](#session-cookie) |
| `NAGO_MAIL_SERVICE`      | `https://mail.worldiety.nago.app` | endpoint of the [Nago Mail Service](/docs/systems/mail_management/#nago-mail-service), `off` disables it |
| `NAGO_MAIL_SERVICE_TOKEN` | not set                   | optional refresh token of the Nago Mail Service                                             |
| `NAGO_AI_SERVICE`        | `https://ai.worldiety.nago.app` | endpoint of the Nago AI Service of [AI Management](/docs/systems/ai_management/), `off` disables it |
| `NAGO_AI_SERVICE_TOKEN`  | not set                    | optional refresh token of the Nago AI Service                                               |
| `INITIAL_USER_EMAIL`     | not set                    | mail address of the first user for the [onboarding](/docs/systems/onboarding_management/)  |
| `HUB_ONBOARDING_MAIL`    | not set                    | read by the onboarding, if `INITIAL_USER_EMAIL` is empty; the wdyhub sets it                |

`NAGO_HOST` and `NAGO_PORT` are deprecated aliases of `HOST` and `PORT`.

The variables from `HOST` to `NO_SSL` are applied before your configuration function runs, so calls like
`cfg.SetHost` or `cfg.SetDataDir` in your code override them. The others are read when the system which uses them
is enabled.

{{< callout type="warning" >}}
Some container runtimes, e.g. Docker, set `HOSTNAME` to the container ID. Set it explicitly to your public DNS
name, otherwise generated links point to the wrong host.
{{< /callout >}}

At startup Nago logs all environment variables. Values of variables whose names hint at secrets or personal data,
like `KEY`, `TOKEN`, `PASS` or `EMAIL`, and passwords within URLs are masked.

## Debug mode

The debug mode is on by default on macOS and Windows and off on all other systems; change it with
`cfg.Debug(bool)`. In debug mode Nago

- logs human-readable text instead of JSON,
- allows cross-origin requests and the wire from a local development server on another port, which the frontend
  development server needs.

The debug mode does not change the session cookie.

## Session cookie

The session cookie is `HttpOnly` and `SameSite=Lax`. Without `NO_SSL`, each request decides whether it is
`Secure`: a request which came through https, directly or through a reverse proxy, gets a `Secure` cookie with the
prefix `__Host-`, a plain http request a cookie without both. So a server behind an https proxy can be used
directly over plain http at the same time, e.g. in a local network, and login works over `http://localhost`.

A request counts as https if it came by TLS, or if `X-Forwarded-Proto` or `Forwarded` names `https`. A request
with `X-Forwarded-For`, `Forwarded` or `X-Real-IP`, but without any protocol, counts as https as well, because
that is the usual setup of a proxy. Behind a proxy which serves plain http and sends such headers, set
`NO_SSL=true`. See [Session Management](/docs/systems/session_management/#security) for the other rules of the
cookie.

## Reverse proxy

Terminate TLS in a reverse proxy in front of the application, and let it forward the protocol
(`X-Forwarded-Proto` or `Forwarded`) and the host (`Host`, `X-Forwarded-Host` or `Forwarded`). Nago accepts the
connection of a page, the wire, only from pages of the application: the `Origin` of the browser must match the
host of the request or the host which the proxy forwards. Otherwise, a page of another application on the same
parent domain could act as the user. Clients without an `Origin`, like native apps, are accepted.

The wire is a websocket. If a proxy or firewall blocks it, the frontend falls back to HTTP long polling
(`POST /wire/poll` and `/wire/send`), when two attempts fail before one has opened or none opens within three
seconds, and remembers this for 24 hours. A poll waits at most 25 seconds, which stays below the idle timeouts of
common proxies. Append `?_transport=http` to the address of a page to force long polling. Prefer a proxy which
forwards websockets anyway, because long polling costs more requests.

## Windows, links and uploads

- A window belongs to the session which created it. Another session cannot connect to it, even if it knows its
  ID; it gets a request to reload instead and thus a window of its own. An upload into a window is accepted only
  from its session.
- The download links of `wnd.ExportFiles` and the links of streamed data carry a random token and work only for
  the session and the user of their window at the time they were created, and only while the window lives. Any
  other request gets 404. Following a link does not keep its window alive. A transfer which has started is aborted
  after 24 hours at the latest.
- The browser uploads files in parts of 16 MiB with requests to `/api/nago/v1/transfer/`. Such a request may wait up to
  40 seconds for its answer, thus a timeout of the proxy must be longer. The proxy must also allow request bodies of that size, e.g. with `client_max_body_size 32m;` for
  nginx, which allows only 1 MiB by default, and should not store them, e.g. with `proxy_request_buffering off;`. A file
  may not exceed the `MaxBytes` of its `core.ImportFilesOptions`, 512 MiB by default for `OnCompletion`.
- Images and the program bundles of a window are delivered with `Cache-Control: private`. Use `cfg.SetImageAccess`
  to check who may load an image, see [Image Management](/docs/systems/image_management/).

## Master key

Secrets, sessions and other sensitive data are encrypted with a 32 byte master key. If `NAGO_MASTER_KEY` is not
set, Nago generates a random key on the first start and stores it in `.masterkey` in the data directory. Anyone
who can read the data directory can therefore decrypt it; for production, provide the key from your secret
management:

```bash
export NAGO_MASTER_KEY=$(openssl rand -hex 32)
```

Keep the key safe and separate from your backups. Without it, the encrypted parts of a backup cannot be restored.
The [backup system](/docs/systems/backup_management/) can export and replace the key.

## Running as a systemd service

```ini
[Service]
ExecStart=/opt/myapp/myapp
DynamicUser=yes
StateDirectory=myapp
Environment=HOST=127.0.0.1 PORT=3000 HOSTNAME=myapp.example.com
EnvironmentFile=/etc/myapp/secrets.env
Restart=on-failure
```

systemd creates `/var/lib/myapp` and passes it as `STATE_DIRECTORY`, which Nago uses as data directory as is,
without appending the application ID. On `systemctl stop`, Nago receives `SIGTERM` and shuts down gracefully.

If the application cannot start, because a migration fails or the port is taken, it logs
`shutdown, the application could not start` and exits with code 1, so that systemd, Kubernetes or a hub treat it
as a failure. A regular stop exits with code 0.

After a restore has been confirmed in the [backup system](/docs/systems/backup_management/#restore), the
application shuts down gracefully and replaces itself by a new process of the same executable, with the same
arguments and environment. The process id stays the same, thus systemd, Kubernetes or a hub see no end. If that is
not possible, e.g. on Windows, it exits with code 1, and `Restart=on-failure` starts it again.

## Reset the admin password

A new instance gets its first account by the [onboarding](/docs/systems/onboarding_management/), if the
application enables it: set `INITIAL_USER_EMAIL` and open the application.

If nobody can log in anymore, enable the bootstrap admin `admin@localhost` with the `nago-adm` tool. Stop the
application first, because the database is locked while it runs:

```bash
go run go.wdy.de/nago/cmd/nago-adm@latest -app=com.example.myapp -cmd=admin-reset -pwd='<new password>' -lifetime=1h
```

Pass `-data-dir=<dir>` if the data directory is not `~/.nago/<application ID>`, e.g. the directory of
`STATE_DIRECTORY`. After the next start, log in as `admin@localhost` and fix the accounts. The account expires
after the given lifetime, counted from the moment you run the tool; `-lifetime=0` keeps it enabled
indefinitely.

## Operating checklist

- A written license agreement with worldiety, see [Installation](../../getting-started/installation/#license).
- `HOST`, `PORT` and `HOSTNAME` set, TLS terminated in a reverse proxy which forwards protocol, host and
  websockets.
- Mail delivery: an SMTP secret shared with the group *System*, or the Nago Mail Service reachable.
- A persistent data directory and a backup of it.
- `NAGO_MASTER_KEY` set and stored separately from the backups.
- No hard-coded bootstrap admin passwords in the code.
