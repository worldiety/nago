// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"strings"
)

// alwaysReturned are the lower-cased top-level attributes, which are returned regardless of the projection.
var alwaysReturned = []string{"schemas", "id", "meta"}

// Project returns a deep copy of the resource, reduced according to the attributes and excludedAttributes query
// parameters (RFC 7644 §3.4.2.5). If attributes is not empty, only the listed attributes are returned. The
// excludedAttributes are removed afterwards. Names may be top-level attributes ("userName"), dotted
// sub-attributes ("name.givenName", "emails.value") and URN-qualified ("urn:...:enterprise:2.0:User:department",
// or the extension URN itself for the whole extension). Names are matched case-insensitively, unknown names are
// ignored. The attributes schemas, id and meta are always returned. The given resource is not modified.
func Project(r Resource, attributes, excludedAttributes []string) Resource {
	if r == nil {
		return nil
	}

	out := r.Clone()
	if inc := buildProjection(r, attributes); inc != nil && !inc.all {
		for _, k := range alwaysReturned {
			inc.children[k] = &projection{all: true}
		}

		out = Resource(include(out, inc))
	}

	if exc := buildProjection(r, excludedAttributes); exc != nil && !exc.all {
		for _, k := range alwaysReturned {
			delete(exc.children, k)
		}

		exclude(out, exc)
	}

	return out
}

// projection is a tree of lower-cased attribute names. A node with all set selects the whole attribute.
type projection struct {
	all      bool
	children map[string]*projection
}

// buildProjection returns the tree of the given attribute names or nil, if there are none.
func buildProjection(r Resource, names []string) *projection {
	var root *projection
	for _, name := range names {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}

		if root == nil {
			root = &projection{children: map[string]*projection{}}
		}

		ap, err := parsePath(name)
		if err != nil {
			continue
		}

		keys := ap.keys(r, "")
		if ap.sub != "" {
			keys = append(keys, ap.sub)
		}

		node := root
		for _, k := range keys {
			k = strings.ToLower(k)
			child := node.children[k]
			if child == nil {
				child = &projection{children: map[string]*projection{}}
				node.children[k] = child
			}

			node = child
		}

		node.all = true
	}

	return root
}

// include returns a new object with the selected attributes of m.
func include(m map[string]any, p *projection) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		c := p.children[strings.ToLower(k)]
		if c == nil {
			continue
		}

		if c.all {
			out[k] = v
			continue
		}

		if sm, ok := asMap(v); ok {
			if sub := include(sm, c); len(sub) > 0 {
				out[k] = sub
			}

			continue
		}

		if list, ok := asSlice(v); ok {
			var elems []any
			for _, e := range list {
				if em, ok := asMap(e); ok {
					if sub := include(em, c); len(sub) > 0 {
						elems = append(elems, sub)
					}
				}
			}

			if len(elems) > 0 {
				out[k] = elems
			}
		}
	}

	return out
}

// exclude removes the selected attributes from m in place.
func exclude(m map[string]any, p *projection) {
	for k, v := range m {
		c := p.children[strings.ToLower(k)]
		if c == nil {
			continue
		}

		if c.all {
			delete(m, k)
			continue
		}

		if sm, ok := asMap(v); ok {
			exclude(sm, c)
			continue
		}

		if list, ok := asSlice(v); ok {
			for _, e := range list {
				if em, ok := asMap(e); ok {
					exclude(em, c)
				}
			}
		}
	}
}
