---
title: File Manager
weight: 126
---

Files and folders in two views which the user sorts by dragging. On the left, a
[tree view](/docs/components/composite/tree_view/) with `OnMove` expands a folder while an entry is held over it. On the
right, a [drag list](/docs/components/layout/drag_list/) with the layout `DragTiles` shows as many columns as fit, and
`DropInto` makes its folders take other entries. Both apply the same rule: the archive rejects folders with an error.

![File Manager](screenshot.webp)

{{< example-code >}}
