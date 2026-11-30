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
	"strconv"
	"strings"
)

// attrPath is a parsed attribute path of RFC 7644 like "name.givenName",
// "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager" or `emails[type eq "work"].value`.
type attrPath struct {
	// raw is the attribute part before a value filter as written, including the URN prefix.
	raw string
	// urn is the URN prefix (everything before the last colon) or empty if not qualified. If raw is a known schema
	// URN, urn is raw and names is empty.
	urn string
	// names are the attribute and sub-attribute names after the URN prefix.
	names []string
	// filter is the optional value filter, which applies to the elements of the last name.
	filter Filter
	// sub is the optional sub-attribute after the value filter.
	sub string
}

// knownSchemas are the schema URNs, which are recognized as a whole and not split at their last colon.
var knownSchemas = []string{SchemaUser, SchemaGroup, SchemaEnterpriseUser}

func isKnownSchema(s string) bool {
	for _, k := range knownSchemas {
		if strings.EqualFold(k, s) {
			return true
		}
	}

	return false
}

func hasURNPrefix(s string) bool {
	return len(s) >= 4 && strings.EqualFold(s[:4], "urn:")
}

// isCoreSchema reports whether the urn addresses top-level attributes. If coreSchema is empty, both core schemas
// [SchemaUser] and [SchemaGroup] are core.
func isCoreSchema(urn, coreSchema string) bool {
	if coreSchema != "" {
		return strings.EqualFold(urn, coreSchema)
	}

	return strings.EqualFold(urn, SchemaUser) || strings.EqualFold(urn, SchemaGroup)
}

// validName reports whether s is a valid attribute name (RFC 7643 §2.1 ATTRNAME, leniently also allowing a leading
// digit, '-' or '_').
func validName(s string) bool {
	if s == "" {
		return false
	}

	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '$':
		default:
			return false
		}
	}

	return true
}

// newAttrPath splits a raw attribute path into its URN prefix and the dotted names.
func newAttrPath(raw string) (*attrPath, error) {
	ap := &attrPath{raw: raw}
	attr := raw
	if hasURNPrefix(raw) {
		if isKnownSchema(raw) {
			ap.urn = raw
			return ap, nil
		}

		i := strings.LastIndexByte(raw, ':')
		ap.urn, attr = raw[:i], raw[i+1:]
	}

	names := strings.Split(attr, ".")
	for _, n := range names {
		if !validName(n) {
			return nil, fmt.Errorf("invalid attribute path %q", raw)
		}
	}

	ap.names = names
	return ap, nil
}

// parsePath parses a complete PATCH or attribute path.
func parsePath(s string) (*attrPath, error) {
	p := &parser{s: strings.TrimSpace(s)}
	ap, err := p.parseAttrPath()
	if err != nil {
		return nil, err
	}

	if !p.eof() {
		return nil, p.errorf("unexpected %q", p.s[p.pos:])
	}

	return ap, nil
}

// keys returns the chain of object keys from the root to the attribute addressed by the path, without the value
// filter and its sub-attribute. A path of the core schema starts at the top level, a path of another schema starts
// at the extension object keyed by its URN (using the existing spelling of root, if any). A raw path, which equals
// an existing top-level URN key or an entry of the schemas attribute, addresses that extension object as a whole.
// An empty result addresses the root itself.
func (p *attrPath) keys(root map[string]any, coreSchema string) []string {
	urn, names := p.urn, p.names
	if urn != "" && len(names) > 0 && isContainerKey(root, p.raw) {
		urn, names = p.raw, nil
	}

	if urn == "" || isCoreSchema(urn, coreSchema) {
		return names
	}

	k := urn
	if existing, ok := findKey(root, urn); ok {
		k = existing
	}

	return append([]string{k}, names...)
}

// isContainerKey reports whether raw is the URN of an extension object of the root.
func isContainerKey(root map[string]any, raw string) bool {
	if !hasURNPrefix(raw) {
		return false
	}

	if v, ok := getFold(root, raw); ok {
		if _, ok := asMap(v); ok {
			return true
		}
	}

	schemas, _ := getFold(root, "schemas")
	list, _ := asSlice(schemas)
	for _, s := range list {
		if str, ok := s.(string); ok && strings.EqualFold(str, raw) {
			return true
		}
	}

	return false
}

// parser is a recursive descent parser for filters (RFC 7644 §3.4.2.2) and attribute paths (RFC 7644 §3.5.2).
type parser struct {
	s       string
	pos     int
	inValue bool // inside the brackets of a value filter
}

func (p *parser) eof() bool {
	return p.pos >= len(p.s)
}

func (p *parser) peek() byte {
	if p.eof() {
		return 0
	}

	return p.s[p.pos]
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func (p *parser) skipSpace() {
	for !p.eof() && isSpace(p.s[p.pos]) {
		p.pos++
	}
}

func (p *parser) errorf(format string, args ...any) error {
	return fmt.Errorf("at position %d: %s", p.pos, fmt.Sprintf(format, args...))
}

// expect skips whitespace and consumes c.
func (p *parser) expect(c byte) error {
	p.skipSpace()
	if p.peek() != c {
		if p.eof() {
			return p.errorf("expected %q but found the end", c)
		}

		return p.errorf("expected %q but found %q", c, p.s[p.pos:])
	}

	p.pos++
	return nil
}

// hasFold reports whether the input continues with s, ignoring case.
func (p *parser) hasFold(s string) bool {
	end := p.pos + len(s)
	return end <= len(p.s) && strings.EqualFold(p.s[p.pos:end], s)
}

// keyword consumes the case-insensitive keyword (after optional whitespace), if it is delimited by whitespace or
// an opening parenthesis.
func (p *parser) keyword(kw string) bool {
	save := p.pos
	p.skipSpace()
	end := p.pos + len(kw)
	if p.hasFold(kw) && (end == len(p.s) || isSpace(p.s[end]) || p.s[end] == '(') {
		p.pos = end
		return true
	}

	p.pos = save
	return false
}

// readToken reads until whitespace or one of the delimiters ()[]".
func (p *parser) readToken() string {
	start := p.pos
	for !p.eof() {
		c := p.s[p.pos]
		if isSpace(c) || c == '(' || c == ')' || c == '[' || c == ']' || c == '"' {
			break
		}

		p.pos++
	}

	return p.s[start:p.pos]
}

// parseAttrPath parses attrPath ["[" valFilter "]" ["." subAttr]].
func (p *parser) parseAttrPath() (*attrPath, error) {
	start := p.pos
	raw := p.readToken()
	if raw == "" {
		if p.eof() {
			return nil, p.errorf("expected an attribute path but found the end")
		}

		return nil, p.errorf("expected an attribute path but found %q", p.s[p.pos:])
	}

	ap, err := newAttrPath(raw)
	if err != nil {
		p.pos = start
		return nil, p.errorf("%v", err)
	}

	if p.peek() != '[' {
		return ap, nil
	}

	if p.inValue {
		return nil, p.errorf("nested value filters are not supported")
	}

	if len(ap.names) == 0 {
		return nil, p.errorf("a value filter requires an attribute name")
	}

	p.pos++
	p.inValue = true
	f, err := p.parseOr()
	p.inValue = false
	if err != nil {
		return nil, err
	}

	if err := p.expect(']'); err != nil {
		return nil, err
	}

	ap.filter = f
	if p.peek() == '.' {
		p.pos++
		sub := p.readToken()
		if !validName(sub) {
			return nil, p.errorf("invalid sub-attribute %q", sub)
		}

		ap.sub = sub
	}

	return ap, nil
}

// parseOr parses FILTER *("or" FILTER).
func (p *parser) parseOr() (Filter, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}

	for p.keyword("or") {
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}

		left = orFilter{left, right}
	}

	return left, nil
}

// parseAnd parses FILTER *("and" FILTER).
func (p *parser) parseAnd() (Filter, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}

	for p.keyword("and") {
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}

		left = andFilter{left, right}
	}

	return left, nil
}

// parseUnary parses "not" "(" FILTER ")", "(" FILTER ")" or an attribute expression.
func (p *parser) parseUnary() (Filter, error) {
	p.skipSpace()
	if p.hasFold("not") {
		save := p.pos
		p.pos += 3
		p.skipSpace()
		if p.peek() == '(' {
			p.pos++
			f, err := p.parseOr()
			if err != nil {
				return nil, err
			}

			if err := p.expect(')'); err != nil {
				return nil, err
			}

			return notFilter{f}, nil
		}

		p.pos = save
	}

	if p.peek() == '(' {
		p.pos++
		f, err := p.parseOr()
		if err != nil {
			return nil, err
		}

		if err := p.expect(')'); err != nil {
			return nil, err
		}

		return f, nil
	}

	return p.parseAttrExp()
}

// parseAttrExp parses attrPath "pr", attrPath compareOp compValue or a value path.
func (p *parser) parseAttrExp() (Filter, error) {
	ap, err := p.parseAttrPath()
	if err != nil {
		return nil, err
	}

	if ap.filter != nil && ap.sub == "" {
		return &attrFilter{path: ap}, nil
	}

	p.skipSpace()
	opStart := p.pos
	op := strings.ToLower(p.readToken())
	switch op {
	case "pr":
		return &attrFilter{path: ap, op: op, exact: isCaseExact(ap)}, nil
	case "eq", "ne", "co", "sw", "ew", "gt", "ge", "lt", "le":
		p.skipSpace()
		lit, err := p.parseValue()
		if err != nil {
			return nil, err
		}

		return &attrFilter{path: ap, op: op, value: lit, exact: isCaseExact(ap)}, nil
	case "":
		return nil, p.errorf("expected an operator after %q", ap.raw)
	default:
		p.pos = opStart
		return nil, p.errorf("unsupported operator %q", op)
	}
}

// parseValue parses a comparison value: a JSON string, number, true, false or null. Leniently, any other bare
// token is taken as a string, e.g. externalId eq jyoung.
func (p *parser) parseValue() (literal, error) {
	if p.peek() == '"' {
		s, err := p.readString()
		return literal{kind: litString, str: s}, err
	}

	start := p.pos
	for !p.eof() {
		c := p.s[p.pos]
		if isSpace(c) || c == ')' || c == ']' {
			break
		}

		p.pos++
	}

	tok := p.s[start:p.pos]
	switch strings.ToLower(tok) {
	case "":
		return literal{}, p.errorf("expected a comparison value")
	case "true":
		return literal{kind: litBool, b: true, str: "true"}, nil
	case "false":
		return literal{kind: litBool, b: false, str: "false"}, nil
	case "null":
		return literal{kind: litNull}, nil
	}

	if c := tok[0]; (c == '-' || c >= '0' && c <= '9') && json.Valid([]byte(tok)) {
		f, err := strconv.ParseFloat(tok, 64)
		if err == nil {
			return literal{kind: litNumber, str: tok, num: f}, nil
		}
	}

	return literal{kind: litString, str: tok}, nil
}

// readString reads a JSON string literal including its escapes.
func (p *parser) readString() (string, error) {
	start := p.pos
	p.pos++ // opening quote
	for !p.eof() {
		switch p.s[p.pos] {
		case '\\':
			p.pos += 2
			continue
		case '"':
			p.pos++
			var s string
			if err := json.Unmarshal([]byte(p.s[start:p.pos]), &s); err != nil {
				return "", p.errorf("invalid string literal %s: %v", p.s[start:p.pos], err)
			}

			return s, nil
		}

		p.pos++
	}

	p.pos = start
	return "", p.errorf("unterminated string literal")
}
