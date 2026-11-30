// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

// Values of [Error.ScimType] as defined by RFC 7644 §3.12.
const (
	// ScimTypeInvalidFilter indicates a filter with invalid syntax or an unsupported operator.
	ScimTypeInvalidFilter = "invalidFilter"
	// ScimTypeTooMany indicates a filter, which yields more results than the service provider returns.
	ScimTypeTooMany = "tooMany"
	// ScimTypeUniqueness indicates a value, which is already used by another resource (usually with status 409).
	ScimTypeUniqueness = "uniqueness"
	// ScimTypeMutability indicates an attempt to modify a read-only or immutable attribute.
	ScimTypeMutability = "mutability"
	// ScimTypeInvalidSyntax indicates a request body, which is not parsable or violates the schema.
	ScimTypeInvalidSyntax = "invalidSyntax"
	// ScimTypeInvalidPath indicates an invalid PATCH path.
	ScimTypeInvalidPath = "invalidPath"
	// ScimTypeNoTarget indicates a PATCH path, which does not yield an attribute to operate on.
	ScimTypeNoTarget = "noTarget"
	// ScimTypeInvalidValue indicates a missing or incompatible value.
	ScimTypeInvalidValue = "invalidValue"
	// ScimTypeInvalidVers indicates an unsupported SCIM protocol version.
	ScimTypeInvalidVers = "invalidVers"
	// ScimTypeSensitive indicates a request, which must not contain sensitive information in its URI.
	ScimTypeSensitive = "sensitive"
)

// Error is a SCIM error as defined by RFC 7644 §3.12. Its JSON representation is the error message with the
// [SchemaError] schema, see [Error.MarshalJSON].
type Error struct {
	// Status is the HTTP status code, e.g. 400.
	Status int
	// ScimType is the optional detail error keyword, e.g. [ScimTypeInvalidPath]. It is empty if not applicable.
	ScimType string
	// Detail is an optional human-readable message.
	Detail string
}

// NewError returns a new [Error] with the given HTTP status, scimType keyword and detail message.
func NewError(status int, scimType, detail string) *Error {
	return &Error{Status: status, ScimType: scimType, Detail: detail}
}

// badRequest returns a new [Error] with status 400.
func badRequest(scimType, detail string) *Error {
	return NewError(http.StatusBadRequest, scimType, detail)
}

// Error returns a message like "scim: 400 invalidPath: detail".
func (e *Error) Error() string {
	s := "scim: " + strconv.Itoa(e.Status)
	if e.ScimType != "" {
		s += " " + e.ScimType
	}

	if e.Detail != "" {
		s += ": " + e.Detail
	}

	return s
}

// MarshalJSON returns the SCIM error message like {"schemas":[SchemaError],"status":"400","scimType":"...",
// "detail":"..."}. As required by RFC 7644 §3.12 the status is a string. The scimType and detail are omitted if
// empty.
func (e *Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Schemas  []string `json:"schemas"`
		Status   string   `json:"status"`
		ScimType string   `json:"scimType,omitempty"`
		Detail   string   `json:"detail,omitempty"`
	}{
		Schemas:  []string{SchemaError},
		Status:   strconv.Itoa(e.Status),
		ScimType: e.ScimType,
		Detail:   e.Detail,
	})
}

// AsError returns the [Error] in the chain of err. Any other error is reported as an internal server error with
// status 500 and without exposing its message. AsError returns nil if err is nil.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}

	var e *Error
	if errors.As(err, &e) && e != nil {
		return e
	}

	return NewError(http.StatusInternalServerError, "", "internal server error")
}

// WriteJSON writes v as JSON with the given HTTP status and the [ContentType] header.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	buf, err := json.Marshal(v)
	if err != nil {
		return err
	}

	w.Header().Set("Content-Type", ContentType)
	w.WriteHeader(status)
	_, err = w.Write(buf)
	return err
}

// WriteError writes err as a SCIM error response, see [AsError]. A nil err is written as an internal server error.
func WriteError(w http.ResponseWriter, err error) {
	e := AsError(err)
	if e == nil {
		e = NewError(http.StatusInternalServerError, "", "internal server error")
	}

	_ = WriteJSON(w, e.Status, e)
}
