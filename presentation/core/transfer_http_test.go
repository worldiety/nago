// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// A connection, which is open but silent, must not occupy a receiver for ever.
func TestPartBodyEndsWithoutAnyByte(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()

	body := &partBody{body: server, setDeadline: server.SetReadDeadline, silence: 50 * time.Millisecond}
	buf := make([]byte, 10)
	for range 3 {
		// slower than the limit in total, but never silent for too long
		go func() {
			time.Sleep(30 * time.Millisecond)
			_, _ = client.Write([]byte("x"))
		}()

		if n, err := body.Read(buf); n != 1 || err != nil {
			t.Fatalf("got %d %v", n, err)
		}
	}

	// the receiver itself may take as long as it wants
	time.Sleep(100 * time.Millisecond)
	go func() { _, _ = client.Write([]byte("x")) }()
	if n, err := body.Read(buf); n != 1 || err != nil {
		t.Fatalf("got %d %v", n, err)
	}

	if _, err := body.Read(buf); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}

func TestPartBodyIsInterrupted(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()

	body := &partBody{body: server, setDeadline: server.SetReadDeadline, silence: time.Hour}
	failed := make(chan error, 1)
	go func() {
		_, err := body.Read(make([]byte, 1))
		failed <- err
	}()

	time.Sleep(20 * time.Millisecond)
	body.interrupt()
	if err := <-failed; !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("got %v", err)
	}

	if _, err := body.Read(make([]byte, 1)); !errors.Is(err, errPartGivenUp) {
		t.Fatalf("got %v", err)
	}
}

// The next request of the same connection must not notice anything.
func TestPartBodyLeavesTheConnection(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()

	body := &partBody{body: server, setDeadline: server.SetReadDeadline, silence: 20 * time.Millisecond}
	go func() { _, _ = client.Write([]byte("x")) }()
	if _, err := io.ReadFull(body, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}

	body.done()
	body.interrupt()
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = client.Write([]byte("y"))
	}()
	if _, err := io.ReadFull(server, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
}
