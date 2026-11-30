// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	pscim "go.wdy.de/nago/pkg/scim"
)

// serverOwned are the attributes, which the server sets and which are never stored as sent.
var serverOwned = []string{"id", "meta", "password"}

// stored returns the resource as it is kept in a record: as sent, but without the attributes of the server.
func stored(res pscim.Resource, extra ...string) (json.RawMessage, error) {
	r := res.Clone()
	for k := range r {
		if slices.ContainsFunc(append(serverOwned, extra...), func(name string) bool { return strings.EqualFold(k, name) }) {
			delete(r, k)
		}
	}

	return json.Marshal(r)
}

// set replaces the attribute, whatever spelling the client has used.
func set(r pscim.Resource, name string, value any) {
	for k := range r {
		if strings.EqualFold(k, name) {
			delete(r, k)
		}
	}

	r[name] = value
}

// field returns the value of the key of an object case-insensitively.
func field(m map[string]any, name string) (any, bool) {
	if v, ok := m[name]; ok {
		return v, true
	}

	for k, v := range m {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}

	return nil, false
}

// str returns the string value of the key of an object.
func str(m map[string]any, name string) string {
	v, _ := field(m, name)
	s, _ := v.(string)
	return s
}

// withMeta sets id, schemas and meta of a resource, which has been read from a record.
func withMeta(raw json.RawMessage, id string, resourceType string, schema string, created, lastModified time.Time) (pscim.Resource, error) {
	r, err := pscim.ParseResource(raw)
	if err != nil {
		return nil, fmt.Errorf("cannot parse stored resource %s: %w", id, err)
	}

	if _, ok := field(r, "schemas"); !ok {
		r["schemas"] = []any{schema}
	}

	set(r, "id", id)
	set(r, "meta", map[string]any{
		"resourceType": resourceType,
		"created":      created.UTC().Format(time.RFC3339),
		"lastModified": lastModified.UTC().Format(time.RFC3339),
	})

	return r, nil
}

func notFound(kind, id string) error {
	return pscim.NewError(http.StatusNotFound, "", fmt.Sprintf("%s %s not found", kind, id))
}

func invalidValue(detail string) error {
	return pscim.NewError(http.StatusBadRequest, "invalidValue", detail)
}

func uniqueness(detail string) error {
	return pscim.NewError(http.StatusConflict, "uniqueness", detail)
}
