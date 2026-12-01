---
title: Onboarding
weight: 114
---

Sets up the first account of an empty instance with [Onboarding](/docs/systems/onboarding_management/): as long as
there is no user, every page shows the setup, which sends a code to the address in `INITIAL_USER_EMAIL` and then
creates the account with the role declared by `cfg.DeclareSystemRole`. The tutorial replaces `Deliver`, so the code
is written to the log instead of being mailed. Start it with an empty data directory
(`~/.nago/de.worldiety.tutorial_114`):

```bash
INITIAL_USER_EMAIL=me@example.com go run go.wdy.de/nago/example/cmd/tutorial-114-onboarding@latest
```

Without the variable, the setup explains to the operators what is missing:

![Onboarding](screenshot.webp)

{{< example-code >}}
