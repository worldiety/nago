// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application_test

import (
	"net/http"
	"testing"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/nagotest"
)

// In debug mode, a page of another http origin, e.g. another port of the same machine, may call the application,
// but never reads a response with the session of the user: CORS allows the origin without credentials.
func TestDebugCORSWithoutCredentials(t *testing.T) {
	const origin = "http://localhost:5173"
	serve := func(debug bool) string {
		return nagotest.Serve(t, func(c *application.Configurator) {
			c.SetApplicationID("de.worldiety.corstest")
			c.Debug(debug)
		})
	}
	do := func(method, url string, header map[string]string) http.Header {
		t.Helper()
		req, _ := http.NewRequest(method, url, nil)
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.Header
	}

	base := serve(true)
	for name, h := range map[string]http.Header{
		"request": do(http.MethodGet, base+"/api/nago/v1/instance", map[string]string{"Origin": origin}),
		"preflight": do(http.MethodOptions, base+"/api/nago/v1/instance", map[string]string{
			"Origin":                         origin,
			"Access-Control-Request-Method":  http.MethodGet,
			"Access-Control-Request-Headers": "Authorization",
		}),
	} {
		if got := h.Get("Access-Control-Allow-Origin"); got != origin {
			t.Errorf("debug %s: Access-Control-Allow-Origin %q, want %q", name, got, origin)
		}
		if got := h.Values("Access-Control-Allow-Credentials"); len(got) > 0 {
			t.Errorf("debug %s: Access-Control-Allow-Credentials %q, want none", name, got)
		}
	}

	// the counter row: without debug mode, no origin is allowed at all
	h := do(http.MethodGet, serve(false)+"/api/nago/v1/instance", map[string]string{"Origin": origin})
	if got := h.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("without debug: Access-Control-Allow-Origin %q, want none", got)
	}
}
