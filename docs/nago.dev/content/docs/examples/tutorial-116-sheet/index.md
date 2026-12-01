---
title: Sheet
weight: 116
---

A [sheet](/docs/components/basic/sheet/) with 50,000 rows, which asks the application only for the cells it shows.
The header row and the first column are frozen, cells have text, select, number and checkbox editors, a merged
cell, styles and a cell with a clickable view. Edits, sorting and filtering go through functions which stand for the use
cases of the application (`OnEdit`, `OnSort`, `OnFilter`); the sheet only shows their result. Selected ranges can
be copied to and pasted from Excel.

![Sheet](screenshot.webp)

{{< example-code >}}
