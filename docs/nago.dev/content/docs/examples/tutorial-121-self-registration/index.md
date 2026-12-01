---
title: Self-Registration
weight: 121
---

Lets anonymous visitors create an account themselves, see [User Management](/docs/systems/user_management/): the
tutorial stores `user.Settings` with `SelfRegistration`, `SelfPasswordReset`, the contact fields to ask for and the
consents of the last step. The login page then links to `account/register`, where a visitor enters a mail address;
the mailed link opens the rest of the registration. Without an SMTP server or the Nago Mail Service, the mail stays
in the outgoing queue: log in as the bootstrap admin and open `admin/mail/outgoing` to find the link.

![Self-Registration](screenshot.webp)

{{< example-code >}}
