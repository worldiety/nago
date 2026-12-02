// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
)

// parseSSE reads a text/event-stream and dispatches each event with its type and its data. The type is the event
// name, or, without one, the type field of the data, which the Responses API always sets. Multi-line data fields
// are joined, comment lines (keep-alive pings) and the closing [DONE] are ignored.
func parseSSE(r io.Reader, onEvent func(event string, data []byte) error) error {
	sc := bufio.NewScanner(r)
	// a completed response carries the whole output in a single frame, so use a generous buffer
	sc.Buffer(make([]byte, 0, 64*1024), 32*1024*1024)

	var event string
	var data []byte

	dispatch := func() error {
		defer func() {
			event = ""
			data = nil
		}()

		if len(data) == 0 || string(data) == "[DONE]" {
			return nil
		}

		if event == "" {
			var head struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(data, &head)
			event = head.Type
		}

		return onEvent(event, data)
	}

	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if err := dispatch(); err != nil {
				return err
			}
		case strings.HasPrefix(line, ":"):
			// comment / keep-alive ping, ignore
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			d := strings.TrimPrefix(line[len("data:"):], " ")
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, d...)
		}
	}

	if err := sc.Err(); err != nil {
		return err
	}

	// flush a trailing event without terminating blank line
	return dispatch()
}
