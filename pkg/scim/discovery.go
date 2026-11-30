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

// ServiceProviderConfig returns the service provider configuration (RFC 7643 §5) for the /ServiceProviderConfig
// endpoint. baseURL is the SCIM root like "https://host/scim/v2" and is used for meta.location. PATCH and filters
// (with at most [MaxResults] results) are supported, bulk, sort, etag and changePassword are not, and the only
// authentication scheme is an OAuth bearer token. Each call returns a new resource.
func ServiceProviderConfig(baseURL string) Resource {
	baseURL = strings.TrimRight(baseURL, "/")
	return Resource{
		"schemas": []any{SchemaServiceProviderConfig},
		"patch":   map[string]any{"supported": true},
		"bulk": map[string]any{
			"supported":      false,
			"maxOperations":  0,
			"maxPayloadSize": 0,
		},
		"filter": map[string]any{
			"supported":  true,
			"maxResults": MaxResults,
		},
		"changePassword": map[string]any{"supported": false},
		"sort":           map[string]any{"supported": false},
		"etag":           map[string]any{"supported": false},
		"authenticationSchemes": []any{
			map[string]any{
				"type":        "oauthbearertoken",
				"name":        "OAuth Bearer Token",
				"description": "Authentication scheme using the OAuth Bearer Token Standard",
				"specUri":     "https://www.rfc-editor.org/info/rfc6750",
				"primary":     true,
			},
		},
		"meta": map[string]any{
			"resourceType": "ServiceProviderConfig",
			"location":     baseURL + "/ServiceProviderConfig",
		},
	}
}

// ResourceTypes returns the resource types (RFC 7643 §6) for the /ResourceTypes endpoint: User at /Users with the
// optional enterprise extension and Group at /Groups. baseURL is the SCIM root like "https://host/scim/v2" and is
// used for meta.location. Each call returns new resources.
func ResourceTypes(baseURL string) []Resource {
	baseURL = strings.TrimRight(baseURL, "/")
	return []Resource{
		{
			"schemas":     []any{SchemaResourceType},
			"id":          "User",
			"name":        "User",
			"endpoint":    "/Users",
			"description": "User Account",
			"schema":      SchemaUser,
			"schemaExtensions": []any{
				map[string]any{
					"schema":   SchemaEnterpriseUser,
					"required": false,
				},
			},
			"meta": map[string]any{
				"resourceType": "ResourceType",
				"location":     baseURL + "/ResourceTypes/User",
			},
		},
		{
			"schemas":     []any{SchemaResourceType},
			"id":          "Group",
			"name":        "Group",
			"endpoint":    "/Groups",
			"description": "Group",
			"schema":      SchemaGroup,
			"meta": map[string]any{
				"resourceType": "ResourceType",
				"location":     baseURL + "/ResourceTypes/Group",
			},
		},
	}
}

// Schemas returns minimal schema definitions (RFC 7643 §7) for the /Schemas endpoint: the core User, the
// enterprise User extension and the core Group. Each attribute declares its name, type, multiValued, required,
// caseExact, mutability, returned and uniqueness (server for userName) and complex attributes their
// subAttributes. The common attributes id, externalId and meta are not part of the definitions, as specified by
// RFC 7643 §3.1. The meta.location is not set, because it depends on the base URL. Each call returns new resources.
func Schemas() []Resource {
	return []Resource{
		schemaResource(SchemaUser, "User", "User Account", userAttributes()),
		schemaResource(SchemaEnterpriseUser, "EnterpriseUser", "Enterprise User", enterpriseUserAttributes()),
		schemaResource(SchemaGroup, "Group", "Group", groupAttributes()),
	}
}

func schemaResource(id, name, description string, attrs []attribute) Resource {
	list := make([]any, len(attrs))
	for i, a := range attrs {
		list[i] = a.resource()
	}

	return Resource{
		"schemas":     []any{SchemaSchema},
		"id":          id,
		"name":        name,
		"description": description,
		"attributes":  list,
		"meta": map[string]any{
			"resourceType": "Schema",
		},
	}
}

// attribute is an attribute definition of a schema (RFC 7643 §7).
type attribute struct {
	name            string
	typ             string
	multiValued     bool
	required        bool
	caseExact       bool
	mutability      string
	returned        string
	uniqueness      string
	description     string
	canonicalValues []string
	referenceTypes  []string
	subAttributes   []attribute
}

func (a attribute) resource() map[string]any {
	m := map[string]any{
		"name":        a.name,
		"type":        a.typ,
		"multiValued": a.multiValued,
		"description": a.description,
		"required":    a.required,
		"caseExact":   a.caseExact,
		"mutability":  orDefault(a.mutability, "readWrite"),
		"returned":    orDefault(a.returned, "default"),
		"uniqueness":  orDefault(a.uniqueness, "none"),
	}

	if len(a.canonicalValues) > 0 {
		m["canonicalValues"] = stringsToAny(a.canonicalValues)
	}

	if len(a.referenceTypes) > 0 {
		m["referenceTypes"] = stringsToAny(a.referenceTypes)
	}

	if len(a.subAttributes) > 0 {
		subs := make([]any, len(a.subAttributes))
		for i, s := range a.subAttributes {
			subs[i] = s.resource()
		}

		m["subAttributes"] = subs
	}

	return m
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}

	return s
}

func stringsToAny(s []string) []any {
	out := make([]any, len(s))
	for i, e := range s {
		out[i] = e
	}

	return out
}

func str(name, description string) attribute {
	return attribute{name: name, typ: "string", description: description}
}

// multiValuedComplex returns a typical multi-valued complex attribute with the sub-attributes value, display,
// type and primary.
func multiValuedComplex(name, description string, types ...string) attribute {
	return attribute{
		name:        name,
		typ:         "complex",
		multiValued: true,
		description: description,
		subAttributes: []attribute{
			str("value", "The value."),
			str("display", "A human-readable name, primarily used for display purposes."),
			{name: "type", typ: "string", description: "A label indicating the function.", canonicalValues: types},
			{name: "primary", typ: "boolean", description: "Indicates the primary or preferred value."},
		},
	}
}

func userAttributes() []attribute {
	return []attribute{
		{
			name:        "userName",
			typ:         "string",
			required:    true,
			uniqueness:  "server",
			description: "Unique identifier for the User, typically used by the user to directly authenticate to the service provider.",
		},
		{
			name:        "name",
			typ:         "complex",
			description: "The components of the user's real name.",
			subAttributes: []attribute{
				str("formatted", "The full name, formatted for display."),
				str("familyName", "The family name of the User."),
				str("givenName", "The given name of the User."),
				str("middleName", "The middle name(s) of the User."),
				str("honorificPrefix", "The honorific prefix(es) of the User."),
				str("honorificSuffix", "The honorific suffix(es) of the User."),
			},
		},
		str("displayName", "The name of the User, suitable for display to end-users."),
		str("nickName", "The casual way to address the user in real life."),
		{name: "profileUrl", typ: "reference", referenceTypes: []string{"external"}, description: "A fully qualified URL pointing to a page representing the User's online profile."},
		str("title", "The user's title, such as \"Vice President\"."),
		str("userType", "Used to identify the relationship between the organization and the user."),
		str("preferredLanguage", "Indicates the User's preferred written or spoken language."),
		str("locale", "Used to indicate the User's default location for purposes of localizing items."),
		str("timezone", "The User's time zone in the 'Olson' time zone database format."),
		{name: "active", typ: "boolean", description: "A Boolean value indicating the User's administrative status."},
		multiValuedComplex("emails", "Email addresses for the user.", "work", "home", "other"),
		multiValuedComplex("phoneNumbers", "Phone numbers for the User.", "work", "home", "mobile", "fax", "pager", "other"),
		{
			name:        "addresses",
			typ:         "complex",
			multiValued: true,
			description: "A physical mailing address for this User.",
			subAttributes: []attribute{
				str("formatted", "The full mailing address, formatted for display."),
				str("streetAddress", "The full street address component."),
				str("locality", "The city or locality component."),
				str("region", "The state or region component."),
				str("postalCode", "The zip code or postal code component."),
				str("country", "The country name component."),
				{name: "type", typ: "string", description: "A label indicating the address' function.", canonicalValues: []string{"work", "home", "other"}},
				{name: "primary", typ: "boolean", description: "Indicates the primary or preferred address."},
			},
		},
		{
			name:        "groups",
			typ:         "complex",
			multiValued: true,
			mutability:  "readOnly",
			description: "A list of groups to which the user belongs.",
			subAttributes: []attribute{
				{name: "value", typ: "string", mutability: "readOnly", description: "The identifier of the User's group."},
				{name: "$ref", typ: "reference", caseExact: true, mutability: "readOnly", referenceTypes: []string{"User", "Group"}, description: "The URI of the corresponding 'Group' resource."},
				{name: "display", typ: "string", mutability: "readOnly", description: "A human-readable name."},
				{name: "type", typ: "string", mutability: "readOnly", canonicalValues: []string{"direct", "indirect"}, description: "A label indicating the attribute's function."},
			},
		},
		multiValuedComplex("roles", "A list of roles for the User."),
	}
}

func enterpriseUserAttributes() []attribute {
	return []attribute{
		str("employeeNumber", "Numeric or alphanumeric identifier assigned to a person."),
		str("costCenter", "Identifies the name of a cost center."),
		str("organization", "Identifies the name of an organization."),
		str("division", "Identifies the name of a division."),
		str("department", "Identifies the name of a department."),
		{
			name:        "manager",
			typ:         "complex",
			description: "The User's manager.",
			subAttributes: []attribute{
				str("value", "The id of the SCIM resource representing the User's manager."),
				{name: "$ref", typ: "reference", caseExact: true, referenceTypes: []string{"User"}, description: "The URI of the SCIM resource representing the User's manager."},
				{name: "displayName", typ: "string", mutability: "readOnly", description: "The displayName of the User's manager."},
			},
		},
	}
}

func groupAttributes() []attribute {
	return []attribute{
		str("displayName", "A human-readable name for the Group."),
		{
			name:        "members",
			typ:         "complex",
			multiValued: true,
			description: "A list of members of the Group.",
			subAttributes: []attribute{
				{name: "value", typ: "string", mutability: "immutable", description: "Identifier of the member of this Group."},
				{name: "$ref", typ: "reference", caseExact: true, mutability: "immutable", referenceTypes: []string{"User", "Group"}, description: "The URI corresponding to a SCIM resource that is a member of this Group."},
				{name: "display", typ: "string", mutability: "readOnly", description: "A human-readable name of the member."},
				{name: "type", typ: "string", mutability: "immutable", canonicalValues: []string{"User", "Group"}, description: "A label indicating the type of resource."},
			},
		},
	}
}
