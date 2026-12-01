---
title: Theme
weight: 55
---

Proposes the colors of the application with `cfg.SetThemeDefaults`, calculated by `theme.ColorsFrom` from three
base colors. The proposal is never stored: it applies until an administrator saves own colors and again after a
reset. `cfgtheme.Enable` adds a page for the colors of the light and the dark mode to the admin center, which the
button opens for a user with the permission, e.g. the bootstrap admin.

![Theme](screenshot.webp)

{{< example-code >}}
