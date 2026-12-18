---
title: Kanban Board
weight: 125
---

A Kanban board with a [drag list](/docs/components/layout/drag_list/) per column. The user drags a card between two
others or into another column, and the cards make space for it. `OnMove` applies the move with `ApplyDragMove`, or
rejects it with an error: at most three tasks can be in progress. The last column only accepts cards from the one
before (`Accepts`). Below the board, a list on its own sorts an agenda, whose first entry is fixed.

![Kanban Board](screenshot.webp)

{{< example-code >}}
