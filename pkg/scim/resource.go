// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Resource is a SCIM resource as a generic JSON object. Values are kept exactly as sent: numbers are decoded as
// [json.Number], nested objects as map[string]any and arrays as []any. Attribute names keep the spelling of the
// client, but every lookup by this package is case-insensitive as required by RFC 7643 §2.1. Attributes of a
// schema extension live in a nested object, whose key is the extension URN (e.g. [SchemaEnterpriseUser]).
type Resource map[string]any

// ParseResource decodes a resource from the given JSON. The JSON must be a single object. Numbers are kept as
// [json.Number]. The returned error is an [Error] with status 400 and scimType invalidSyntax.
func ParseResource(data []byte) (Resource, error) {
	v, err := decodeJSON(data)
	if err != nil {
		return nil, badRequest(ScimTypeInvalidSyntax, "invalid JSON: "+err.Error())
	}

	m, ok := v.(map[string]any)
	if !ok {
		return nil, badRequest(ScimTypeInvalidSyntax, "resource must be a JSON object")
	}

	return Resource(m), nil
}

// Get returns the value at the given attribute path. Supported are simple names ("userName"), sub-attributes
// ("name.givenName"), URN-qualified names ("urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department",
// where a core schema URN addresses a top-level attribute) and value paths (`emails[type eq "work"].value`), which
// return the first match. A sub-attribute of a multi-valued attribute without a value filter (e.g.
// "emails.value") returns all found values as []any. Names are matched case-insensitively. JSON null is reported as
// absent. The returned value is not copied, nested objects are of type map[string]any.
func (r Resource) Get(path string) (any, bool) {
	ap, err := parsePath(path)
	if err != nil {
		return nil, false
	}

	keys := ap.keys(r, "")
	if len(keys) == 0 {
		return r, r != nil
	}

	vals, fanned := resolve(map[string]any(r), keys)
	if ap.filter != nil {
		for _, v := range flatten(vals) {
			m, ok := asMap(v)
			if !ok || !ap.filter.Match(m) {
				continue
			}

			if ap.sub == "" {
				return m, true
			}

			if sv, ok := getFold(m, ap.sub); ok && sv != nil {
				return sv, true
			}
		}

		return nil, false
	}

	if !fanned {
		if len(vals) == 1 && vals[0] != nil {
			return vals[0], true
		}

		return nil, false
	}

	var out []any
	for _, v := range flatten(vals) {
		if v != nil {
			out = append(out, v)
		}
	}

	if len(out) == 0 {
		return nil, false
	}

	return out, true
}

// String returns the value at the given path (see [Resource.Get]) converted to a string. Strings are returned as
// is, numbers and booleans are formatted. It returns the empty string, if the value is absent or not a scalar.
func (r Resource) String(path string) string {
	v, ok := r.Get(path)
	if !ok {
		return ""
	}

	s, _ := scalarString(v)
	return s
}

// Clone returns a deep copy of the resource.
func (r Resource) Clone() Resource {
	if r == nil {
		return nil
	}

	return Resource(deepCopy(map[string]any(r)).(map[string]any))
}

// Bool interprets v leniently as a boolean. Accepted are JSON booleans and the strings "true" and "false" in any
// case, because Microsoft Entra ID sends e.g. the active attribute as "False" unless the aadOptscim062020 flag is
// set. The ok result is false for any other value.
func Bool(v any) (value bool, ok bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}

	return false, false
}

// ReferenceValue returns the referenced identifier of a reference like the enterprise manager attribute, which
// clients send in different shapes: as a plain string id, as an object with a value sub-attribute like
// {"value":"<id>"} or as an array of such objects, in which case the first element with a value is used.
func ReferenceValue(v any) (string, bool) {
	if s, ok := asSlice(v); ok {
		for _, e := range s {
			if id, ok := ReferenceValue(e); ok {
				return id, true
			}
		}

		return "", false
	}

	if m, ok := asMap(v); ok {
		v, _ = getFold(m, "value")
	}

	s, ok := scalarString(v)
	if !ok || s == "" {
		return "", false
	}

	return s, true
}

// decodeJSON decodes a single JSON value with [json.Decoder.UseNumber] and rejects trailing data.
func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the JSON value")
	}

	return v, nil
}

// asMap returns v as a JSON object, if it is one.
func asMap(v any) (map[string]any, bool) {
	switch t := v.(type) {
	case map[string]any:
		return t, t != nil
	case Resource:
		return t, t != nil
	}

	return nil, false
}

// asSlice returns v as a JSON array, if it is one. Typed slices are converted into a new []any with the same
// elements.
func asSlice(v any) ([]any, bool) {
	switch t := v.(type) {
	case []any:
		return t, true
	case []map[string]any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = e
		}
		return out, true
	case []Resource:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = map[string]any(e)
		}
		return out, true
	case []string:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = e
		}
		return out, true
	}

	return nil, false
}

// findKey returns the key of m, which matches name case-insensitively. An exact match wins, otherwise the
// lexicographically smallest of the case-insensitive matches is returned to stay deterministic.
func findKey(m map[string]any, name string) (string, bool) {
	if _, ok := m[name]; ok {
		return name, true
	}

	found, ok := "", false
	for k := range m {
		if strings.EqualFold(k, name) && (!ok || k < found) {
			found, ok = k, true
		}
	}

	return found, ok
}

// getFold returns the value of the key, which matches name case-insensitively.
func getFold(m map[string]any, name string) (any, bool) {
	k, ok := findKey(m, name)
	if !ok {
		return nil, false
	}

	return m[k], true
}

// deleteFold deletes all keys, which match name case-insensitively.
func deleteFold(m map[string]any, name string) {
	for k := range m {
		if strings.EqualFold(k, name) {
			delete(m, k)
		}
	}
}

// sortedKeys returns the keys of m in lexicographical order.
func sortedKeys(m map[string]any) []string {
	return slices.Sorted(maps.Keys(m))
}

// scalarString returns the string representation of a JSON scalar (string, number or boolean).
func scalarString(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case json.Number:
		return t.String(), true
	case bool:
		return strconv.FormatBool(t), true
	case int:
		return strconv.Itoa(t), true
	case int8:
		return strconv.FormatInt(int64(t), 10), true
	case int16:
		return strconv.FormatInt(int64(t), 10), true
	case int32:
		return strconv.FormatInt(int64(t), 10), true
	case int64:
		return strconv.FormatInt(t, 10), true
	case uint:
		return strconv.FormatUint(uint64(t), 10), true
	case uint8:
		return strconv.FormatUint(uint64(t), 10), true
	case uint16:
		return strconv.FormatUint(uint64(t), 10), true
	case uint32:
		return strconv.FormatUint(uint64(t), 10), true
	case uint64:
		return strconv.FormatUint(t, 10), true
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32), true
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64), true
	}

	return "", false
}

// toFloat returns the value of a JSON number. Strings are not converted.
func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		s, _ := scalarString(t)
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	}

	return 0, false
}

// deepCopy returns a deep copy of a JSON value. Unknown types are returned as is.
func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		if t == nil {
			return t
		}

		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = deepCopy(e)
		}
		return m
	case Resource:
		return t.Clone()
	case []any:
		if t == nil {
			return t
		}

		s := make([]any, len(t))
		for i, e := range t {
			s[i] = deepCopy(e)
		}
		return s
	case []map[string]any:
		if t == nil {
			return t
		}

		s := make([]map[string]any, len(t))
		for i, e := range t {
			s[i] = deepCopy(e).(map[string]any)
		}
		return s
	case []Resource:
		if t == nil {
			return t
		}

		s := make([]Resource, len(t))
		for i, e := range t {
			s[i] = e.Clone()
		}
		return s
	case []string:
		return slices.Clone(t)
	}

	return v
}

// isPresent reports whether v has a non-empty value as required by the "pr" filter operator: not null, not the
// empty string, and for arrays and objects at least one present element.
func isPresent(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case string:
		return t != ""
	}

	if s, ok := asSlice(v); ok {
		return slices.ContainsFunc(s, isPresent)
	}

	if m, ok := asMap(v); ok {
		for _, e := range m {
			if isPresent(e) {
				return true
			}
		}

		return false
	}

	return true
}

// isClear reports whether an add or replace value clears the attribute, which is the case for null and "".
func isClear(v any) bool {
	if v == nil {
		return true
	}

	s, ok := v.(string)
	return ok && s == ""
}

// resolve walks the keys from v. A multi-valued attribute in the middle of the chain fans out over its elements,
// which is reported by fanned. The values at the end of the chain are returned as found (arrays are not
// flattened). Absent and null values are skipped.
func resolve(v any, keys []string) (vals []any, fanned bool) {
	if len(keys) == 0 {
		return []any{v}, false
	}

	if m, ok := asMap(v); ok {
		child, ok := getFold(m, keys[0])
		if !ok || child == nil {
			return nil, false
		}

		return resolve(child, keys[1:])
	}

	if s, ok := asSlice(v); ok {
		var out []any
		for _, e := range s {
			found, _ := resolve(e, keys)
			out = append(out, found...)
		}

		return out, true
	}

	return nil, false
}

// flatten replaces each array in vals by its elements.
func flatten(vals []any) []any {
	var out []any
	for _, v := range vals {
		if s, ok := asSlice(v); ok {
			out = append(out, s...)
			continue
		}

		out = append(out, v)
	}

	return out
}
