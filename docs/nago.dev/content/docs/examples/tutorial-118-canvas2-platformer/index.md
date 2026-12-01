---
title: Canvas Platformer
weight: 118
---

A 2D platformer on a [canvas](/docs/components/basic/canvas2/), which a program of the gostrict subset runs in the
browser. The game reports a finished level to its backend, which keeps the best time of all players and pushes it
to every open game, also to those of other windows and users. The sprites are drawn in Go and served as a
resource.

![Canvas Platformer](screenshot.webp)

{{< example-code footer="false" >}}

The game, package `game`, runs in the browser. Because it is Go, `game_test.go` plays it natively in a test:

{{< example-code name="tutorial-118-canvas2-platformer" file="game/*.go" footer="false" >}}

The messages between the game and its backend:

{{< example-code name="tutorial-118-canvas2-platformer" file="game/messages/*.go" >}}
