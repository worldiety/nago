---
title: Theme Management
---

Theme Management holds the corporate identity of the application: the colors for light and dark mode, the
fonts, logos and app icons, legal links (imprint, privacy policy, terms) and the provider contact. Colors and
fonts are applied to all windows; a change through the use cases reaches the open windows at once, without a
reload.

![The colors page in the admin center](colors.webp)

## Enable

```go
themes := std.Must(cfg.ThemeManagement()) // application.ThemeManagement
```

Theme Management is always enabled when the application starts; call it only to get its use cases.
`application.ThemeManagement` has the single field `UseCases theme.UseCases`. The data is stored as the global
settings type `theme.Settings`, see [Settings Management](../settings_management/).

The admin page for the colors is optional:

```go
import cfgtheme "go.wdy.de/nago/application/theme/cfg"

themes := std.Must(cfgtheme.Enable(cfg)) // cfgtheme.Management
```

`cfgtheme.Management` has the fields `UseCases theme.UseCases` and `Pages uitheme.Pages` with the path `Colors`,
which is `admin/theme/colors`.

## Propose the colors

The application proposes its colors with `cfg.SetThemeDefaults`. `theme.ColorsFrom` calculates both modes from
three base colors:

```go
cfg.SetThemeDefaults(theme.ColorsFrom(theme.BaseColors{
	Main:        "#1B8C30",
	Interactive: "#F7A823",
	Accent:      "#03613D",
}))
```

The proposal applies as long as no colors have been stored, e.g. on the first start, and after a reset. It is
never stored itself, so a changed proposal of a later release reaches every installation which has not been
customized. Once an administrator saves colors, those always win. Without a proposal, Nago uses
`theme.DefaultBaseColors`.

Do not store the proposal with `UpdateColors`: a reset would then fall back to the defaults of Nago instead of
your colors. The stored theme colors override the core color set registered with `cfg.ColorSet`; use
`cfg.ColorSet` for your own color namespaces.

## Use cases

| Use case              | Description                                                                         |
|-----------------------|-------------------------------------------------------------------------------------|
| `Calculations`        | Functions which derive color sets (`DarkMode`, `LightMode`, `TrueDarkMode`, `TrueLightMode`) from base colors. |
| `ReadCustomization`   | Returns the choice of the user: the base colors and the adjusted colors of both modes. Without one, it is derived from the current colors. |
| `UpdateCustomization` | Stores the choice of the user and the colors calculated from it and applies them.  |
| `UpdateColors`        | Stores the colors for dark and light mode directly and applies them.               |
| `ReadColors`          | Returns the stored colors, else the proposal of the application, else the defaults of Nago. |
| `HasColors`           | Reports whether colors are stored.                                                  |
| `ResetColors`         | Removes the stored colors and the choice of the user, so that the proposal applies again at once. |
| `UpdateFonts`         | Stores the global fonts and applies them.                                           |
| `ReadFonts`           | Returns the global fonts.                                                           |

`theme.Customization` keeps per mode the three base colors and the colors which the user has adjusted, so that a
choice can be edited again.

## Permissions

| Permission                 | Allows to                                         |
|----------------------------|---------------------------------------------------|
| `nago.theme.colors.read`   | read the colors and the choice of the user        |
| `nago.theme.colors.update` | change and reset the colors, open the colors page |

## UI

With `cfgtheme.Enable`, the admin center shows the card *Farben* (*Colors*) in the group *Darstellung*
(*Appearance*) to users with `nago.theme.colors.update`. The page `admin/theme/colors` edits the three base colors of the light and the dark
mode and shows a preview before saving. In the simple mode, a changed base color calculates all colors of its mode
anew and discards single adjustments. The advanced mode lets you adjust every calculated color, and keeps the
adjustments when a base color changes. *Auf Standard zurücksetzen* (*Reset to defaults*) returns to the proposal of the application.

![Theme settings](theme.webp)

Logos, legal links, provider data, slogan and fonts are edited in the admin center under *Einstellungen* →
*Theme*. This generic form does not show the colors. Logos and links show at the next render; fonts changed in
this form take effect after a restart.

## Related

- [Tutorial: theme](/docs/examples/tutorial-55-theme/) proposes the colors and enables the colors page.
- [Tutorial: custom font](/docs/examples/tutorial-60-customfont/) sets the fonts.
- [Tutorial: colors](/docs/examples/tutorial-08-colors/) registers a custom color namespace.
- [Theming](/docs/concepts/theming/)
