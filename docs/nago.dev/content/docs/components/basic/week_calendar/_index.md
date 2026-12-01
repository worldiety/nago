---
title: Week Calendar
---

A week calendar shows up to seven days as columns over a time axis, with the events of each day as blocks. The user
spans an interval in free time, moves a block, also to another day, changes its duration at its bottom edge and
clicks a block, with the mouse, a pen, a finger (after holding it for half a second) or the keyboard. Use it for
bookings and schedules of a week. It lives in package `presentation/ui/weekcal`. For a timeline over months or a
year, use the [Calendar](../../composite/calendar/).

![Week Calendar](week_calendar.webp)

```go
events := core.AutoState[[]weekcal.Event](wnd).Init(func() []weekcal.Event {
	return []weekcal.Event{
		{ID: "1", Day: 0, From: 9 * 60, To: 10*60 + 30, Title: "Planning", Text: "Room 2"},
		{ID: "2", Day: 1, From: 11 * 60, To: 12 * 60, Title: "Review", Color: "#c62828"},
		{ID: "3", Day: 2, From: 12 * 60, To: 13 * 60, Title: "Lunch", Fixed: true},
		{ID: "4", Day: 3, From: 8*60 + 30, To: 10 * 60, Title: "Workshop"},
		{ID: "5", Day: 3, From: 9 * 60, To: 11 * 60, Title: "Support", Color: "#2e7d32"},
	}
})

return weekcal.WeekCalendar("week",
	weekcal.Day{Title: "Monday", Subtitle: "Nov 3", Today: true},
	weekcal.Day{Title: "Tuesday", Subtitle: "Nov 4"},
	weekcal.Day{Title: "Wednesday", Subtitle: "Nov 5"},
	weekcal.Day{Title: "Thursday", Subtitle: "Nov 6"},
	weekcal.Day{Title: "Friday", Subtitle: "Nov 7"},
).
	Append(events.Get()...).
	Range(8*60, 14*60).
	Now(0, 10*60+45).
	OnSelect(func(s weekcal.Span) error {
		e := weekcal.Event{ID: fmt.Sprint(len(events.Get()) + 1), Day: s.Day, From: s.From, To: s.To, Title: "New"}
		events.Set(append(slices.Clone(events.Get()), e))
		return nil
	}).
	OnMove(func(m weekcal.Move) error {
		list := slices.Clone(events.Get())
		i := slices.IndexFunc(list, func(e weekcal.Event) bool { return e.ID == m.ID })
		if i < 0 {
			return fmt.Errorf("event %s not found", m.ID)
		}
		list[i].Day, list[i].From, list[i].To = m.Day, m.From, m.To
		events.Set(list)
		return nil
	}).
	Frame(Frame{Width: L880})
```

Times are minutes since midnight of a day, a wall clock without a time zone, so a day always has 1440 minutes
(`weekcal.MinutesPerDay`). A day is the index of a column, starting at 0. An event which crosses midnight must be
split into one event per day, each with its own id. A `Fixed` event can only be clicked. An event which lies partly
outside of the visible range is cut at the edge and marked; events entirely outside are counted per day at the top
or the bottom.

By default, the calendar shows 06:00 to 22:00 in a raster of 15 minutes, with 48dp per hour, the full width and the
height of its range. With a smaller height, it scrolls vertically; if a day gets less than 96dp, it scrolls
horizontally and the time axis stays.

Every action of the user is an event for your use cases: `OnClick` gets the id of a clicked event, `OnSelect` a
`weekcal.Span` in free time and `OnMove` a `weekcal.Move` with the new and the old interval, so that you can detect an
event, which has been changed elsewhere in the meantime. The calendar does not trust the client: it passes an action
only if it is valid for the calendar of the last render, e.g. a moved event must still be shown where the user
started the gesture. An error of `OnSelect` or `OnMove` is shown in the calendar until the next action; if your
application changes nothing, a moved event jumps back. Without `OnSelect`, the free time cannot be used, and without
`OnMove`, the events cannot be moved.

`Validate` checks the days, the events and the settings, e.g. 1 to 7 days, unique event ids, a step of
`weekcal.Steps` and a range in that step. An invalid calendar renders the description of the error instead; set
`OnInvalid` to render your own view. If a render leaves the calendar out for a moment, e.g. while an error replaces
it, call `weekcal.KeepStates(wnd, stateID)` so that the calendar finds its states again afterward.

## Constructors

| Constructor | Description |
|---|---|
| `func WeekCalendar(id string, days ...Day) TWeekCalendar` | WeekCalendar creates a calendar with 1 to 7 days, see `MaxDays`. The id must be unique within the window. |

## Functions

| Function | Description |
|---|---|
| `func KeepStates(wnd core.Window, stateID string)` | KeepStates keeps the states of the calendar with the state id, see `StateID`, in a render, which does not render the calendar, e.g. while an error tile stands in its place, so that the calendar finds them again afterward, with the same pointers. |

## Methods

| Method | Description |
|---|---|
| `Append(events ...Event) TWeekCalendar` | Append appends events, like `calendar.TCalendar.Append`, also several times, e.g. in a loop. |
| `ClickSpan(minutes int) TWeekCalendar` | ClickSpan sets the duration in minutes, which a click into free time or the enter key on the cursor spans, a multiple of `Step`. |
| `Disabled(disabled bool) TWeekCalendar` | Disabled shows the calendar without any action. |
| `Frame(frame ui.Frame) TWeekCalendar` | Frame sets the size of the calendar. |
| `HourHeight(dp float64) TWeekCalendar` | HourHeight sets the height of an hour in dp, 24 to 240. |
| `ID() string` | ID returns the id of the calendar, e.g. to name it in a message. |
| `MaxEvents(n int) TWeekCalendar` | MaxEvents sets the largest number of events, which Validate accepts, e.g. to bound the size of the tree. |
| `Now(day, minute int) TWeekCalendar` | Now shows the line of the current time in the column of the day at the minute. |
| `OnClick(fn func(id string)) TWeekCalendar` | OnClick is invoked with the id of an event, which the user clicked. |
| `OnInvalid(fn func(err error) core.View) TWeekCalendar` | OnInvalid sets the view, which Render shows instead of a calendar, which is invalid, see `Validate`, e.g. to report the error of the application elsewhere. |
| `OnMove(fn func(m Move) error) TWeekCalendar` | OnMove is invoked with a move of an event, also to another day, or with a change of its duration. |
| `OnSelect(fn func(s Span) error) TWeekCalendar` | OnSelect is invoked with an interval, which the user spanned in free time; a click into free time spans `ClickSpan`. |
| `Range(from, to int) TWeekCalendar` | Range sets the visible minutes, 0 <= from < to <= 1440, both in the raster of `Step`. |
| `StateID(id string) TWeekCalendar` | StateID sets the id, from which the states of the calendar derive, if it shall differ from its id, e.g. with a prefix of the caller. |
| `Step(minutes int) TWeekCalendar` | Step sets the raster in minutes, one of `Steps`. |
| `Validate() error` | Validate returns the first violation of the rules of the days, the events and the settings, or nil. |

## Related

- [Calendar](../../composite/calendar/), [Time Field](../time_field/), [Date Picker](../../composite/date_picker/)
- Tutorials: [Week calendar](/docs/examples/tutorial-120-weekcal/)
