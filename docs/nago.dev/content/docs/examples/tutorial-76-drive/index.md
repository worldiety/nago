---
title: Drive
weight: 76
---

How to enable the drive system, open a drive which everybody may read and write, and embed the file browser with `uidrive.PageDrive`.

The user uploads files with the buttons or drops them, including entire folders, onto the file browser. Files, whose size and
modification date have not changed, are skipped, so an interrupted upload of a large folder is simply repeated. To offer
the same elsewhere, call the use case `PutFiles` of the drive in the `OnSelect` of a
[File Drop Area](/docs/components/layout/file_drop_area/).

{{< example-code >}}
