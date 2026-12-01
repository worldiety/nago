---
title: Week Calendar
weight: 120
---

A [week calendar](/docs/components/basic/week_calendar/) with overlapping and fixed entries, muted days, a marker
for now and entries which are off the grid or start before the visible hours. Dragging in free time creates a
booking (`OnSelect`), dragging a block moves it and its lower edge changes the duration (`OnMove`), a click selects
it (`OnClick`); the bookings are kept by the application, which may reject a change. A smaller calendar with a
`Range` sits in a draggable tile and in a dialog, and the window renders again every second without interrupting a
drag.

![Week Calendar](screenshot.webp)

{{< example-code >}}
