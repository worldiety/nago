---
title: Web Push
weight: 122
---

Sends push notifications to the browsers of users with [Web Push](/docs/systems/push_management/). Sign in as the
bootstrap admin and open *Zu den Benachrichtigungen*: only the button of `uipush.Card` lets the browser ask for the
permission, and with `AccountSection` the account view offers the same as a switch. The buttons send a
notification to yourself, at once with `Send` or after ten seconds with `SendToMe`, and a click on it opens the
route `order` with its values. Web push requires https or localhost.

![Web Push](screenshot.webp)

{{< example-code >}}
