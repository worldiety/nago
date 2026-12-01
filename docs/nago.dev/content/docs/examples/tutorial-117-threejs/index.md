---
title: three.js
weight: 117
---

A [three.js](/docs/components/basic/threejs/) scene, which a program of the gostrict subset builds and animates
in the browser: a torus knot with balls on orbits. The program reports clicks to its backend in Go, which answers
with a random color over a `program.Channel`, and the buttons change the speed. Both instances on the page
animate at the frame rate of the browser, without the server.

![three.js](screenshot.webp)

{{< example-code footer="false" >}}

The program, package `scene`, runs in the browser:

{{< example-code name="tutorial-117-threejs" file="scene/*.go" footer="false" >}}

The messages between the program and its backend, which both import:

{{< example-code name="tutorial-117-threejs" file="scene/messages/*.go" >}}
