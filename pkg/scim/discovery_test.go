// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"encoding/json"
	"testing"
)

// roundTrip marshals and parses the resource, so that it looks like a resource sent by a client.
func roundTrip(t *testing.T, r Resource) Resource {
	t.Helper()
	buf, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}

	return mustResource(t, string(buf))
}

func TestServiceProviderConfig(t *testing.T) {
	r := roundTrip(t, ServiceProviderConfig("https://host/scim/v2/"))
	want := map[string]string{
		"schemas":                    "",
		`schemas[value eq "x"]`:      "",
		"patch.supported":            "true",
		"filter.supported":           "true",
		"filter.maxResults":          "200",
		"bulk.supported":             "false",
		"sort.supported":             "false",
		"etag.supported":             "false",
		"changePassword.supported":   "false",
		"authenticationSchemes.type": "",
		"meta.resourceType":          "ServiceProviderConfig",
		"meta.location":              "https://host/scim/v2/ServiceProviderConfig",
		`authenticationSchemes[type eq "oauthbearertoken"].primary`: "true",
	}

	for path, w := range want {
		if got := r.String(path); got != w {
			t.Errorf("%s = %q, want %q", path, got, w)
		}
	}

	f, err := ParseFilter(`schemas eq "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"`)
	if err != nil {
		t.Fatal(err)
	}

	if !f.Match(r) {
		t.Errorf("unexpected schemas %v", r["schemas"])
	}
}

func TestResourceTypes(t *testing.T) {
	types := ResourceTypes("https://host/scim/v2")
	if len(types) != 2 {
		t.Fatalf("expected 2 resource types, got %d", len(types))
	}

	user, group := roundTrip(t, types[0]), roundTrip(t, types[1])
	for path, want := range map[string]string{
		"id":            "User",
		"endpoint":      "/Users",
		"schema":        SchemaUser,
		"meta.location": "https://host/scim/v2/ResourceTypes/User",
		`schemaExtensions[schema eq "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"].required`: "false",
	} {
		if got := user.String(path); got != want {
			t.Errorf("user %s = %q, want %q", path, got, want)
		}
	}

	for path, want := range map[string]string{
		"id":            "Group",
		"endpoint":      "/Groups",
		"schema":        SchemaGroup,
		"meta.location": "https://host/scim/v2/ResourceTypes/Group",
	} {
		if got := group.String(path); got != want {
			t.Errorf("group %s = %q, want %q", path, got, want)
		}
	}
}

func TestSchemas(t *testing.T) {
	schemas := Schemas()
	if len(schemas) != 3 {
		t.Fatalf("expected 3 schemas, got %d", len(schemas))
	}

	header, err := ParseFilter(`schemas eq "urn:ietf:params:scim:schemas:core:2.0:Schema" and meta.resourceType eq "Schema"`)
	if err != nil {
		t.Fatal(err)
	}

	byID := map[string]Resource{}
	for _, s := range schemas {
		s = roundTrip(t, s)
		byID[s.String("id")] = s
		if !header.Match(s) {
			t.Errorf("unexpected schema header %v", s)
		}
	}

	tests := []struct {
		schema string
		path   string
		want   string
	}{
		{SchemaUser, `attributes[name eq "userName"].uniqueness`, "server"},
		{SchemaUser, `attributes[name eq "userName"].required`, "true"},
		{SchemaUser, `attributes[name eq "userName"].caseExact`, "false"},
		{SchemaUser, `attributes[name eq "userName"].mutability`, "readWrite"},
		{SchemaUser, `attributes[name eq "userName"].type`, "string"},
		{SchemaUser, `attributes[name eq "active"].type`, "boolean"},
		{SchemaUser, `attributes[name eq "emails"].multiValued`, "true"},
		{SchemaUser, `attributes[name eq "name"].type`, "complex"},
		{SchemaUser, `attributes[name eq "groups"].mutability`, "readOnly"},
		{SchemaUser, "name", "User"},
		{SchemaEnterpriseUser, `attributes[name eq "department"].type`, "string"},
		{SchemaEnterpriseUser, `attributes[name eq "manager"].type`, "complex"},
		{SchemaEnterpriseUser, `attributes[name eq "manager"].multiValued`, "false"},
		{SchemaGroup, `attributes[name eq "displayName"].type`, "string"},
		{SchemaGroup, `attributes[name eq "members"].multiValued`, "true"},
		{SchemaGroup, `attributes[name eq "members"].type`, "complex"},
	}

	for _, tt := range tests {
		s, ok := byID[tt.schema]
		if !ok {
			t.Fatalf("missing schema %s", tt.schema)
		}

		if got := s.String(tt.path); got != tt.want {
			t.Errorf("%s %s = %q, want %q", tt.schema, tt.path, got, tt.want)
		}
	}

	// each call returns new resources
	Schemas()[0]["id"] = "changed"
	if Schemas()[0].String("id") != SchemaUser {
		t.Errorf("Schemas returned shared resources")
	}
}
