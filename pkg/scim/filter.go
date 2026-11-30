// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Filter is a parsed SCIM filter expression (RFC 7644 §3.4.2.2), see [ParseFilter]. A parsed filter is immutable
// and safe for concurrent use.
type Filter interface {
	// Match reports whether the resource satisfies the filter.
	Match(r Resource) bool
}

// ParseFilter parses a SCIM filter expression as used by the filter query parameter, e.g.
// `userName eq "bjensen" and active eq true` or `emails[type eq "work"].value eq "a@b.de"`.
//
// Supported are the operators eq, ne, co, sw, ew, gt, ge, lt, le and pr, the logical operators and, or and
// not(...), parentheses and value paths like `emails[type eq "work" and value co "@b.de"]`, optionally followed by a
// sub-attribute and a comparison. Attribute names may be URN-qualified. Keywords, operators and attribute names
// are case-insensitive, the precedence is not > and > or. Comparison values are JSON strings, numbers, true, false
// and null and leniently also unquoted bare tokens, which are taken as strings (e.g. externalId eq jyoung).
//
// The evaluation by [Filter.Match] follows RFC 7643 §2.1 and RFC 7644 §3.4.2.2: string comparisons ignore the case
// except for the attributes id and externalId, which are case-exact. Booleans compare leniently (see [Bool]), so
// active eq true also matches the string "True". A multi-valued attribute matches if any of its elements matches,
// and a complex value (like an element of emails) compares its value sub-attribute, so `emails eq "a@b.de"` works.
// A date-time string is compared chronologically by gt, ge, lt and le. The operator ne matches, if no value equals
// the comparison value, which includes absent attributes. The comparison with null treats null and absent as equal.
//
// The returned error is an [Error] with status 400 and scimType invalidFilter.
func ParseFilter(s string) (Filter, error) {
	p := &parser{s: s}
	p.skipSpace()
	if p.eof() {
		return nil, badRequest(ScimTypeInvalidFilter, "empty filter")
	}

	f, err := p.parseOr()
	if err == nil {
		p.skipSpace()
		if !p.eof() {
			err = p.errorf("unexpected %q", p.s[p.pos:])
		}
	}

	if err != nil {
		return nil, badRequest(ScimTypeInvalidFilter, "invalid filter: "+err.Error())
	}

	return f, nil
}

type andFilter struct{ left, right Filter }

func (f andFilter) Match(r Resource) bool { return f.left.Match(r) && f.right.Match(r) }

type orFilter struct{ left, right Filter }

func (f orFilter) Match(r Resource) bool { return f.left.Match(r) || f.right.Match(r) }

type notFilter struct{ f Filter }

func (f notFilter) Match(r Resource) bool { return !f.f.Match(r) }

type literalKind int

const (
	litString literalKind = iota
	litNumber
	litBool
	litNull
)

// literal is a comparison value of a filter.
type literal struct {
	kind literalKind
	str  string // the string, the number as written or "true"/"false"
	num  float64
	b    bool
}

// jsonValue returns the literal as a JSON value like [ParseResource] decodes it.
func (l literal) jsonValue() (any, bool) {
	switch l.kind {
	case litString:
		return l.str, true
	case litNumber:
		return json.Number(l.str), true
	case litBool:
		return l.b, true
	}

	return nil, false
}

// attrFilter is an attribute expression. An empty op denotes a bare value path like emails[type eq "work"],
// which matches if any element matches the value filter.
type attrFilter struct {
	path  *attrPath
	op    string
	value literal
	exact bool
}

// isCaseExact reports whether the path is the top-level id or externalId, which compare case-exact.
func isCaseExact(ap *attrPath) bool {
	if ap.filter != nil || len(ap.names) != 1 || (ap.urn != "" && !isCoreSchema(ap.urn, "")) {
		return false
	}

	return strings.EqualFold(ap.names[0], "id") || strings.EqualFold(ap.names[0], "externalId")
}

func (f *attrFilter) Match(r Resource) bool {
	var vals []any
	if keys := f.path.keys(r, ""); len(keys) == 0 {
		vals = []any{map[string]any(r)}
	} else {
		vals, _ = resolve(map[string]any(r), keys)
	}

	vals = flatten(vals)
	if f.path.filter != nil {
		matched := false
		var candidates []any
		for _, v := range vals {
			m, ok := asMap(v)
			if !ok || !f.path.filter.Match(m) {
				continue
			}

			matched = true
			if f.path.sub != "" {
				if sv, ok := getFold(m, f.path.sub); ok && sv != nil {
					candidates = append(candidates, flatten([]any{sv})...)
				}
			}
		}

		if f.op == "" {
			return matched
		}

		vals = candidates
	}

	return f.eval(vals)
}

// eval evaluates the operator against all candidate values.
func (f *attrFilter) eval(candidates []any) bool {
	switch {
	case f.op == "pr":
		return slices.ContainsFunc(candidates, isPresent)
	case f.value.kind == litNull:
		present := slices.ContainsFunc(candidates, isPresent)
		switch f.op {
		case "eq":
			return !present
		case "ne":
			return present
		}

		return false
	case f.op == "ne":
		return !slices.ContainsFunc(candidates, func(v any) bool { return f.compare("eq", v) })
	}

	return slices.ContainsFunc(candidates, func(v any) bool { return f.compare(f.op, v) })
}

// compare compares a single candidate value with the literal.
func (f *attrFilter) compare(op string, v any) bool {
	if m, ok := asMap(v); ok {
		v, ok = getFold(m, "value")
		if !ok {
			return false
		}
	}

	if v == nil {
		return false
	}

	switch f.value.kind {
	case litBool:
		b, ok := Bool(v)
		return ok && op == "eq" && b == f.value.b
	case litNumber:
		if n, ok := toFloat(v); ok && op != "co" && op != "sw" && op != "ew" {
			return ordered(op, cmp.Compare(n, f.value.num))
		}
	}

	s, ok := scalarString(v)
	if !ok {
		return false
	}

	return compareStrings(op, s, f.value.str, f.exact)
}

// compareStrings compares a with b. Date-time strings are ordered chronologically.
func compareStrings(op, a, b string, exact bool) bool {
	switch op {
	case "eq":
		if exact {
			return a == b
		}

		return strings.EqualFold(a, b)
	case "gt", "ge", "lt", "le":
		if ta, err := time.Parse(time.RFC3339Nano, a); err == nil {
			if tb, err := time.Parse(time.RFC3339Nano, b); err == nil {
				return ordered(op, ta.Compare(tb))
			}
		}
	}

	if !exact {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}

	switch op {
	case "co":
		return strings.Contains(a, b)
	case "sw":
		return strings.HasPrefix(a, b)
	case "ew":
		return strings.HasSuffix(a, b)
	}

	return ordered(op, strings.Compare(a, b))
}

// ordered interprets the result of a three-way comparison for the given operator.
func ordered(op string, c int) bool {
	switch op {
	case "eq":
		return c == 0
	case "gt":
		return c > 0
	case "ge":
		return c >= 0
	case "lt":
		return c < 0
	case "le":
		return c <= 0
	}

	return false
}

// eqCondition is an attribute eq value condition of a value filter.
type eqCondition struct {
	name  string
	value any
}

// eqConditions returns the simple "attr eq value" conditions of a filter, which are combined by and. They are used
// to create a missing element of a multi-valued attribute, e.g. {"type":"work"} for emails[type eq "work"].
func eqConditions(f Filter) []eqCondition {
	switch t := f.(type) {
	case andFilter:
		return append(eqConditions(t.left), eqConditions(t.right)...)
	case *attrFilter:
		if t.op != "eq" || t.path.filter != nil || t.path.urn != "" || len(t.path.names) != 1 {
			return nil
		}

		if v, ok := t.value.jsonValue(); ok {
			return []eqCondition{{name: t.path.names[0], value: v}}
		}
	}

	return nil
}
