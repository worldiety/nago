---
title: Time Field
---

A time field is a [Text Field](../text_field/) for a time of day, which the user types, e.g. `8:30`, `8.30`, `0830`
or `8`. Use it where typing is faster than picking, e.g. for the start and end of many bookings. For a duration or a
time picked in a dialog, use the [Time Picker](../../composite/time_picker/).

![Time Field](time_field.webp)

```go
start := core.AutoState[string](wnd).Init(func() string { return "08:30" })
end := core.AutoState[string](wnd).Init(func() string { return "17:75" })

VStack(
	TimeField("Start", start).
		SupportingText("e.g. 8:30, 8.30 or 0830").
		Frame(Frame{Width: L320}),
	TimeField("End", end).
		Frame(Frame{Width: L320}),
).Alignment(Leading).Gap(L16)
```

The field is bound to a `*core.State[string]`. The state holds the time as `HH:MM` from `00:00` to `23:59`, `""` for
an empty field or, if the text is no time, the text as typed. In that case, the field shows an error text, so check
the state in your use case before you save it.

The field reads `:`, `.` or `,` as the separator of hour and minute, and `8:` is `08:00`. Without a separator, one or
two digits are the hour, if they are at most 23, otherwise hour and minute (`73` is `07:03`). Three digits are `H:MM`,
if `MM` is at most 59, otherwise `HH:M` (`830` is `08:30`, `083` is `08:03`), and four digits are `HH:MM`.
So every beginning of a valid time is a time, and typing `0830` shows no error on the way. The field rewrites the text
only at the complete forms, e.g. `8:30` and `0830` become `08:30`. It shows the keyboard for phone numbers on mobile
devices.

## Constructors

| Constructor | Description |
|---|---|
| `func TimeField(label string, state *core.State[string]) TTimeField` | TimeField returns a text field for a time of day, which the user types, bound to the state. |

## Methods

| Method | Description |
|---|---|
| `Disabled(disabled bool) TTimeField` | Disabled enables or disables the field. |
| `ErrorText(text string) TTimeField` | ErrorText sets the error message below the field. |
| `Frame(frame Frame) TTimeField` | Frame sets the layout frame of the field. |
| `Placeholder(placeholder string) TTimeField` | Placeholder sets the text, which an empty field shows. |
| `SupportingText(text string) TTimeField` | SupportingText sets the helper text below the field. |

## Related

- [Text Field](../text_field/)
- [Time Picker](../../composite/time_picker/), [Week Calendar](../week_calendar/)
