---
title: Canvas Photo Book
weight: 119
---

An editor for a double page of a photo book on a [canvas](/docs/components/basic/canvas2/). The editor is a program
of the gostrict subset, which runs in the browser, so dragging, scaling, rotating and snapping react within the
frame. The backend receives the uploads of *Add photos*, serves their images and stores the layout, which the
editor saves after each change, and pushes it to the editors of all other windows.

![Canvas Photo Book](screenshot.webp)

{{< example-code footer="false" >}}

The editor, package `book`, runs in the browser; `book_test.go` edits a page natively like a user:

{{< example-code name="tutorial-119-canvas2-photobook" file="book/*.go" footer="false" >}}

The messages between the editor and its backend:

{{< example-code name="tutorial-119-canvas2-photobook" file="book/messages/*.go" >}}
