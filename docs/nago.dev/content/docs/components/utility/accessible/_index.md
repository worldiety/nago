---
title: Accessible
---

`Accessible` wraps any view and annotates it with [WAI-ARIA](https://www.w3.org/TR/wai-aria/) attributes like a
role, a label, `aria-hidden` or `aria-valuetext`, so that assistive technologies like screen readers understand the
content. Use it for attributes which a component does not offer itself, e.g. to hide a decorative icon or to give a
self-made widget a role and a value. The attributes are applied directly to the element of the content, no
additional element is introduced. It lives in package `presentation/ui/accessibility`.

```go
VStack(
	// a decorative icon, which screen readers skip
	accessibility.Accessible(ImageIcon(icons.Sparkles)).Hidden(true),

	// a self-made progress indicator, which screen readers announce as such
	accessibility.Accessible(
		Text("Step 2 of 5").Padding(Padding{}.All(L8)).Border(Border{}.Radius(L8)),
	).Role(accessibility.RoleProgressBar).
		ValueRange(1, 5).
		ValueNow(2).
		ValueText("Step 2 of 5"),
)
```

The attributes do not change what is visible, so this page has no screenshot. `Hidden(true)` removes the content
from the accessibility tree, but it stays visible. If the content is nil or renders nothing, e.g.
`Accessible(If(false, ...))`, the wrapper renders nothing as well.

The package declares the most common roles as constants of type `AriaRole`, e.g. `RoleButton`, `RoleDialog`,
`RoleHeading`, `RoleImg`, `RoleList`, `RoleProgressBar`, `RoleRegion` and `RoleStatus`. Any valid role works, e.g.
`accessibility.AriaRole("note")`.

## Constructors

| Constructor | Description |
|---|---|
| `func Accessible[T core.View](content T) TAccessible[T]` | Accessible wraps the given content to annotate it with WAI-ARIA attributes. |

## Methods

Every method returns the `TAccessible[T]`.

| Method | Description |
|---|---|
| `Description(description string)` | Description sets the aria-description, which is a human readable description of the content. |
| `Disabled(disabled bool)` | Disabled sets the aria-disabled, which tells that the content is perceivable but not operable. |
| `Expanded(expanded bool)` | Expanded sets the aria-expanded, which tells whether the controlled content is expanded or collapsed. |
| `Hidden(hidden bool)` | Hidden sets the aria-hidden, which removes the content from the accessibility tree, e.g. for decorative content. |
| `Invalid(invalid bool)` | Invalid sets the aria-invalid, which tells that the content has an error. |
| `Label(label string)` | Label sets the aria-label, which defines the accessible name. |
| `LabelledBy(ids ...string)` | LabelledBy sets the aria-labelledby to the ids of the components which label this component. |
| `Pressed(pressed bool)` | Pressed sets the aria-pressed, which turns a button into a toggle button and tells whether it is pressed, e.g. the currently chosen entry of a group of buttons. |
| `Role(role AriaRole)` | Role sets the WAI-ARIA role. |
| `Selected(selected bool)` | Selected sets the aria-selected, e.g. of a tab or an option. |
| `ValueNow(v float64)` | ValueNow sets the aria-valuenow, which is the current value of a range widget. |
| `ValueRange(minValue, maxValue float64)` | ValueRange sets the aria-valuemin and aria-valuemax of a range widget. |
| `ValueText(text string)` | ValueText sets the aria-valuetext, which is a human readable alternative of the current value of a range widget, e.g. "3 of 5 steps" or "medium". |

## Related

- [Keyboard Options](../keyboard_options/), [Conditional rendering](../conditionals/)
- [Image](../../basic/image/) for icons
