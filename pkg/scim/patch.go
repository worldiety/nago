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
	"fmt"
	"reflect"
	"slices"
	"strings"
)

const (
	opAdd     = "add"
	opReplace = "replace"
	opRemove  = "remove"
)

// multiValuedAttributes are the lower-cased names of the multi-valued attributes of RFC 7643. A single value added
// to them is wrapped into an array. Unknown attributes are considered multi-valued, if they already hold an array.
var multiValuedAttributes = map[string]bool{
	"schemas":          true,
	"emails":           true,
	"phonenumbers":     true,
	"ims":              true,
	"photos":           true,
	"addresses":        true,
	"groups":           true,
	"entitlements":     true,
	"roles":            true,
	"x509certificates": true,
	"members":          true,
}

// storedAsSentAttributes are the lower-cased names of attributes, whose add and replace values are stored exactly
// as sent, without appending or merging. The enterprise manager arrives as a string id, an object or an array.
var storedAsSentAttributes = map[string]bool{
	"manager": true,
}

// PatchOp is a single operation of a [PatchRequest] (RFC 7644 §3.5.2).
type PatchOp struct {
	// Op is the operation "add", "replace" or "remove" in any case (Microsoft Entra ID sends "Add", "Replace" and
	// "Remove").
	Op string `json:"op"`
	// Path is the optional attribute path, e.g. `emails[type eq "work"].value`.
	Path string `json:"path,omitempty"`
	// Value is the raw JSON value. It is empty if the operation has no value.
	Value json.RawMessage `json:"value,omitempty"`
}

// PatchRequest is the body of a PATCH request with the [SchemaPatchOp] message schema (RFC 7644 §3.5.2).
type PatchRequest struct {
	// Schemas should contain [SchemaPatchOp], which is not enforced.
	Schemas []string `json:"schemas"`
	// Operations are applied in order. The JSON key is matched case-insensitively, so "operations" is accepted too.
	Operations []PatchOp `json:"Operations"`
}

// ParsePatch decodes a PATCH request. Each op must be add, replace or remove in any case. The returned error is an
// [Error] with status 400 and scimType invalidSyntax.
func ParsePatch(data []byte) (PatchRequest, error) {
	var req PatchRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return PatchRequest{}, badRequest(ScimTypeInvalidSyntax, "invalid PATCH request: "+err.Error())
	}

	for i, op := range req.Operations {
		switch strings.ToLower(strings.TrimSpace(op.Op)) {
		case opAdd, opReplace, opRemove:
		default:
			return PatchRequest{}, badRequest(ScimTypeInvalidSyntax, fmt.Sprintf("operation %d: unsupported op %q", i, op.Op))
		}
	}

	return req, nil
}

// Apply applies all operations in order to the resource. coreSchema is the core schema URN of the resource
// ([SchemaUser] or [SchemaGroup]), so that a URN-qualified path of the core schema addresses a top-level attribute,
// while a path qualified with any other URN addresses the extension object keyed by that URN. On failure Apply
// returns an [Error] with status 400 and the scimType invalidPath, noTarget, invalidValue, invalidSyntax or
// mutability, and r may be partially modified, so callers should apply the request to a [Resource.Clone].
//
// The semantics follow RFC 7644 §3.5.2, tolerating the dialects of Microsoft Entra ID and Okta:
//   - Without a path, the value of add and replace must be an object, whose keys are paths themselves (plain,
//     dotted, value paths or URN-qualified), e.g. {"name.givenName":"Barbara"}.
//   - The value null or "" of add and replace removes the target.
//   - add appends to a multi-valued attribute, skipping elements with an already contained value sub-attribute,
//     merges an object into a complex attribute and sets any other attribute.
//   - replace sets a multi-valued attribute as a whole, merges an object into a complex attribute and sets any
//     other attribute.
//   - The enterprise manager attribute is stored as sent, regardless of its shape.
//   - add and replace on a value path without a matching element create the element from the eq conditions of
//     the filter plus the sub-attribute, e.g. {"type":"work","value":"a@b.de"} for `emails[type eq "work"].value`.
//   - remove with a value on a multi-valued attribute removes only the listed elements, matched by their value
//     sub-attribute (Entra's member removal). On a single-valued attribute, it removes the attribute only if the
//     value refers to the current value. remove on a missing attribute or a non-matching value path is a no-op.
//   - Existing attribute names are matched case-insensitively and keep their spelling.
//   - The server-managed meta attribute is silently ignored. Setting id to its current value is a no-op (Okta
//     sends the id along), any other modification of id fails with scimType mutability.
func (p PatchRequest) Apply(r Resource, coreSchema string) error {
	if r == nil {
		return badRequest(ScimTypeNoTarget, "resource is nil")
	}

	for i, op := range p.Operations {
		pt := &patcher{root: r, core: coreSchema, op: strings.ToLower(strings.TrimSpace(op.Op))}
		if err := pt.apply(op); err != nil {
			e := AsError(err)
			where := fmt.Sprintf("operation %d (%s", i, op.Op)
			if op.Path != "" {
				where += " " + op.Path
			}

			return NewError(e.Status, e.ScimType, where+"): "+e.Detail)
		}
	}

	return nil
}

// patcher applies a single operation.
type patcher struct {
	root Resource
	core string
	op   string
}

func (pt *patcher) apply(op PatchOp) error {
	var val any
	hasVal := false
	if raw := bytes.TrimSpace(op.Value); len(raw) > 0 {
		v, err := decodeJSON(raw)
		if err != nil {
			return badRequest(ScimTypeInvalidSyntax, "invalid value: "+err.Error())
		}

		val, hasVal = v, true
	}

	path := strings.TrimSpace(op.Path)
	switch pt.op {
	case opAdd, opReplace:
		if !hasVal {
			return badRequest(ScimTypeInvalidValue, "missing value")
		}

		if path == "" {
			m, ok := asMap(val)
			if !ok {
				return badRequest(ScimTypeInvalidValue, "the value of an operation without path must be an object")
			}

			return pt.setObject(m)
		}

		ap, err := parsePath(path)
		if err != nil {
			return badRequest(ScimTypeInvalidPath, err.Error())
		}

		return pt.set(ap, val)
	case opRemove:
		if path == "" {
			return badRequest(ScimTypeNoTarget, "remove requires a path")
		}

		ap, err := parsePath(path)
		if err != nil {
			return badRequest(ScimTypeInvalidPath, err.Error())
		}

		if isClear(val) {
			hasVal = false
		}

		return pt.remove(ap, val, hasVal)
	default:
		return badRequest(ScimTypeInvalidSyntax, fmt.Sprintf("unsupported op %q", op.Op))
	}
}

// setObject applies a pathless add or replace, whose value keys are paths.
func (pt *patcher) setObject(m map[string]any) error {
	for _, k := range sortedKeys(m) {
		ap, err := parsePath(k)
		if err != nil {
			return badRequest(ScimTypeInvalidPath, err.Error())
		}

		if err := pt.set(ap, m[k]); err != nil {
			return err
		}
	}

	return nil
}

// guard handles the server-managed top-level attributes id and meta. It reports whether the operation is handled.
func (pt *patcher) guard(keys []string, v any, remove bool) (bool, error) {
	switch {
	case strings.EqualFold(keys[0], "meta"):
		return true, nil
	case strings.EqualFold(keys[0], "id"):
		if !remove && len(keys) == 1 {
			cur, _ := getFold(pt.root, "id")
			a, okA := scalarString(cur)
			b, okB := scalarString(v)
			if okA && okB && a == b {
				return true, nil
			}
		}

		return true, badRequest(ScimTypeMutability, `the attribute "id" is read-only`)
	}

	return false, nil
}

// set applies add or replace to a parsed path.
func (pt *patcher) set(ap *attrPath, v any) error {
	keys := ap.keys(pt.root, pt.core)
	if len(keys) == 0 {
		m, ok := asMap(v)
		if !ok {
			return badRequest(ScimTypeInvalidValue, fmt.Sprintf("the value for %q must be an object", ap.raw))
		}

		return pt.setObject(m)
	}

	if ok, err := pt.guard(keys, v, false); ok {
		return err
	}

	if isClear(v) {
		return pt.removeAt(pt.root, keys, ap, nil, false)
	}

	return pt.setAt(pt.root, keys, ap, v)
}

// setAt walks the keys, creates missing objects and sets the value at the last key.
func (pt *patcher) setAt(m map[string]any, keys []string, ap *attrPath, v any) error {
	if len(keys) == 1 {
		if ap.filter != nil {
			return pt.setFiltered(m, keys[0], ap, v)
		}

		return pt.setKey(m, keys[0], v)
	}

	k, ok := findKey(m, keys[0])
	if !ok || m[k] == nil {
		if !ok {
			k = keys[0]
		}

		child := map[string]any{}
		m[k] = child
		return pt.setAt(child, keys[1:], ap, v)
	}

	if child, ok := asMap(m[k]); ok {
		return pt.setAt(child, keys[1:], ap, v)
	}

	if list, ok := asSlice(m[k]); ok {
		for _, e := range list {
			em, ok := asMap(e)
			if !ok {
				return badRequest(ScimTypeInvalidPath, fmt.Sprintf("the attribute %q has no sub-attributes", k))
			}

			if err := pt.setAt(em, keys[1:], ap, deepCopy(v)); err != nil {
				return err
			}
		}

		m[k] = list
		return nil
	}

	return badRequest(ScimTypeInvalidPath, fmt.Sprintf("the attribute %q has no sub-attributes", k))
}

// setKey sets the attribute name of m to v, according to the add or replace rules.
func (pt *patcher) setKey(m map[string]any, name string, v any) error {
	if isClear(v) {
		deleteFold(m, name)
		return nil
	}

	k, exists := findKey(m, name)
	if !exists {
		k = name
	}

	nv, err := pt.merge(name, m[k], v)
	if err != nil {
		return err
	}

	m[k] = nv
	return nil
}

// merge returns the new value of the attribute name with the current value cur after adding or replacing v.
func (pt *patcher) merge(name string, cur, v any) (any, error) {
	lname := strings.ToLower(name)
	if storedAsSentAttributes[lname] {
		return v, nil
	}

	curList, isList := asSlice(cur)
	multi := multiValuedAttributes[lname]
	if cur == nil {
		if !multi {
			return v, nil
		}

		curList, isList = nil, true
	}

	if isList || multi {
		if !isList {
			curList = []any{cur}
		}

		values, ok := asSlice(v)
		if !ok {
			values = []any{v}
		}

		if pt.op == opReplace {
			return values, nil
		}

		out := slices.Clone(curList)
		for _, e := range values {
			if !slices.ContainsFunc(out, func(o any) bool { return sameElement(o, e) }) {
				out = append(out, e)
			}
		}

		return out, nil
	}

	if cm, ok := asMap(cur); ok {
		if vm, ok := asMap(v); ok {
			for _, k := range sortedKeys(vm) {
				if err := pt.setKey(cm, k, vm[k]); err != nil {
					return nil, err
				}
			}

			return cur, nil
		}
	}

	return v, nil
}

// setFiltered applies add or replace to a value path like emails[type eq "work"] or emails[type eq "work"].value.
func (pt *patcher) setFiltered(m map[string]any, name string, ap *attrPath, v any) error {
	k, exists := findKey(m, name)
	if !exists {
		k = name
	}

	var list []any
	if cur := m[k]; cur != nil {
		l, ok := asSlice(cur)
		if !ok {
			return badRequest(ScimTypeInvalidPath, fmt.Sprintf("the attribute %q is not multi-valued", k))
		}

		list = slices.Clone(l)
	}

	vm, isObject := asMap(v)
	if ap.sub == "" && !isObject {
		return badRequest(ScimTypeInvalidValue, fmt.Sprintf("the value for %q must be an object", ap.raw))
	}

	matched := false
	for i, e := range list {
		em, ok := asMap(e)
		if !ok || !ap.filter.Match(em) {
			continue
		}

		matched = true
		switch {
		case ap.sub != "":
			if err := pt.setKey(em, ap.sub, deepCopy(v)); err != nil {
				return err
			}
		case pt.op == opReplace:
			list[i] = withConditions(ap.filter, vm)
		default:
			for _, sk := range sortedKeys(vm) {
				if err := pt.setKey(em, sk, deepCopy(vm[sk])); err != nil {
					return err
				}
			}
		}
	}

	if !matched {
		if ap.sub != "" {
			vm = map[string]any{ap.sub: v}
		}

		list = append(list, withConditions(ap.filter, vm))
	}

	m[k] = list
	return nil
}

// withConditions returns a deep copy of m, completed by the eq conditions of the filter.
func withConditions(f Filter, m map[string]any) map[string]any {
	out := deepCopy(m).(map[string]any)
	for _, c := range eqConditions(f) {
		if _, ok := findKey(out, c.name); !ok {
			out[c.name] = c.value
		}
	}

	return out
}

// remove applies remove to a parsed path. If hasVal is true, only the listed values are removed.
func (pt *patcher) remove(ap *attrPath, v any, hasVal bool) error {
	keys := ap.keys(pt.root, pt.core)
	if len(keys) == 0 {
		return badRequest(ScimTypeInvalidPath, fmt.Sprintf("cannot remove %q", ap.raw))
	}

	if ok, err := pt.guard(keys, v, true); ok {
		return err
	}

	return pt.removeAt(pt.root, keys, ap, v, hasVal)
}

// removeAt walks the keys and removes the target at the last key. Missing targets are ignored.
func (pt *patcher) removeAt(m map[string]any, keys []string, ap *attrPath, v any, hasVal bool) error {
	k, ok := findKey(m, keys[0])
	if !ok {
		return nil
	}

	cur := m[k]
	if len(keys) > 1 {
		if child, ok := asMap(cur); ok {
			return pt.removeAt(child, keys[1:], ap, v, hasVal)
		}

		if list, ok := asSlice(cur); ok {
			for _, e := range list {
				if em, ok := asMap(e); ok {
					if err := pt.removeAt(em, keys[1:], ap, v, hasVal); err != nil {
						return err
					}
				}
			}
		}

		return nil
	}

	if ap.filter != nil {
		return removeFiltered(m, k, ap)
	}

	if hasVal {
		if list, ok := asSlice(cur); ok {
			values, ok := asSlice(v)
			if !ok {
				values = []any{v}
			}

			var kept []any
			for _, e := range list {
				if !slices.ContainsFunc(values, func(o any) bool { return sameElement(e, o) }) {
					kept = append(kept, e)
				}
			}

			setOrDelete(m, k, kept)
			return nil
		}

		if !refersTo(cur, v) {
			return nil
		}
	}

	delete(m, k)
	return nil
}

// removeFiltered removes the elements matching the value filter or their sub-attribute. A single complex value is
// treated like a list with one element.
func removeFiltered(m map[string]any, k string, ap *attrPath) error {
	cur := m[k]
	if cm, ok := asMap(cur); ok {
		if ap.filter.Match(cm) {
			if ap.sub != "" {
				deleteFold(cm, ap.sub)
			} else {
				delete(m, k)
			}
		}

		return nil
	}

	list, ok := asSlice(cur)
	if !ok {
		return nil
	}

	var kept []any
	for _, e := range list {
		em, ok := asMap(e)
		if !ok || !ap.filter.Match(em) {
			kept = append(kept, e)
			continue
		}

		if ap.sub != "" {
			deleteFold(em, ap.sub)
			kept = append(kept, e)
		}
	}

	setOrDelete(m, k, kept)
	return nil
}

// setOrDelete sets m[k] to the list or deletes k, if the list is empty (the attribute becomes unassigned).
func setOrDelete(m map[string]any, k string, list []any) {
	if len(list) == 0 {
		delete(m, k)
		return
	}

	m[k] = list
}

// identity returns the value sub-attribute of a complex value or the string form of a scalar.
func identity(v any) (string, bool) {
	if m, ok := asMap(v); ok {
		v, ok = getFold(m, "value")
		if !ok {
			return "", false
		}
	}

	return scalarString(v)
}

// sameElement reports whether two elements of a multi-valued attribute are the same, which is decided by their
// value sub-attributes (or scalar values) if both have one, and by deep equality otherwise.
func sameElement(a, b any) bool {
	ia, okA := identity(a)
	ib, okB := identity(b)
	if okA && okB {
		return ia == ib
	}

	return reflect.DeepEqual(a, b)
}

// refersTo reports whether a remove value v refers to the current single value cur. A remove value without any
// identity (e.g. [{"value":null}]) refers to anything.
func refersTo(cur, v any) bool {
	values, ok := asSlice(v)
	if !ok {
		values = []any{v}
	}

	anyIdentity := false
	for _, e := range values {
		if _, ok := identity(e); ok {
			anyIdentity = true
		}

		if sameElement(cur, e) {
			return true
		}
	}

	return !anyIdentity
}
