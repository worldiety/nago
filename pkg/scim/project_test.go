// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"testing"
)

func TestProject(t *testing.T) {
	const user = `{
		"schemas": ["urn:ietf:params:scim:schemas:core:2.0:User"],
		"id": "u1",
		"meta": {"resourceType": "User"},
		"userName": "bjensen",
		"name": {"givenName": "Barbara", "familyName": "Jensen"},
		"emails": [{"value": "a@b.de", "type": "work"}, {"value": "c@d.de", "type": "home"}],
		"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User": {"department": "Sales", "division": "North"}
	}`

	const group = `{
		"schemas": ["urn:ietf:params:scim:schemas:core:2.0:Group"],
		"id": "40734ae655284ad3abcc",
		"externalId": "60f1bb27-2e1e-402d-bcc4-ec999564a194",
		"meta": {"resourceType": "Group", "created": "2018-03-27T19:59:26.000Z", "lastModified": "2018-03-27T19:59:26.000Z"},
		"displayName": "displayName",
		"members": [{"value": "u1"}]
	}`

	tests := []struct {
		name       string
		resource   string
		attributes []string
		excluded   []string
		want       string
	}{
		{
			name:     "entra: excludedAttributes=members",
			resource: group,
			excluded: []string{"members"},
			want: `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:Group"],"id":"40734ae655284ad3abcc","externalId":"60f1bb27-2e1e-402d-bcc4-ec999564a194",
				"meta":{"resourceType":"Group","created":"2018-03-27T19:59:26.000Z","lastModified":"2018-03-27T19:59:26.000Z"},"displayName":"displayName"}`,
		},
		{
			name:     "nothing requested",
			resource: user,
			want:     user,
		},
		{
			name:       "top-level attribute",
			resource:   user,
			attributes: []string{"userName"},
			want:       `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"userName":"bjensen"}`,
		},
		{
			name:       "case-insensitive names",
			resource:   user,
			attributes: []string{" USERNAME "},
			want:       `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"userName":"bjensen"}`,
		},
		{
			name:       "dotted sub-attribute",
			resource:   user,
			attributes: []string{"name.givenName"},
			want:       `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"name":{"givenName":"Barbara"}}`,
		},
		{
			name:       "sub-attribute of multi-valued attribute",
			resource:   user,
			attributes: []string{"emails.value"},
			want:       `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"emails":[{"value":"a@b.de"},{"value":"c@d.de"}]}`,
		},
		{
			name:       "URN-qualified extension attribute",
			resource:   user,
			attributes: []string{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department"},
			want:       `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales"}}`,
		},
		{
			name:       "whole extension",
			resource:   user,
			attributes: []string{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"},
			want:       `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales","division":"North"}}`,
		},
		{
			name:       "URN-qualified core attribute",
			resource:   user,
			attributes: []string{"urn:ietf:params:scim:schemas:core:2.0:User:userName", "unknown"},
			want:       `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"userName":"bjensen"}`,
		},
		{
			name:     "excluded sub-attributes",
			resource: user,
			excluded: []string{"name.givenName", "emails.type", "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:division"},
			want: `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"userName":"bjensen",
				"name":{"familyName":"Jensen"},"emails":[{"value":"a@b.de"},{"value":"c@d.de"}],
				"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales"}}`,
		},
		{
			name:     "schemas, id and meta are always returned",
			resource: group,
			excluded: []string{"id", "meta", "schemas", "members", "externalId"},
			want: `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:Group"],"id":"40734ae655284ad3abcc",
				"meta":{"resourceType":"Group","created":"2018-03-27T19:59:26.000Z","lastModified":"2018-03-27T19:59:26.000Z"},"displayName":"displayName"}`,
		},
		{
			name:       "attributes and excludedAttributes",
			resource:   user,
			attributes: []string{"name", "userName"},
			excluded:   []string{"name.familyName"},
			want:       `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"id":"u1","meta":{"resourceType":"User"},"userName":"bjensen","name":{"givenName":"Barbara"}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := mustResource(t, tt.resource)
			got := Project(r, tt.attributes, tt.excluded)
			if g, w := canonicalJSON(t, got), canonicalJSON(t, mustResource(t, tt.want)); g != w {
				t.Errorf("got  %s\nwant %s", g, w)
			}

			if canonicalJSON(t, r) != canonicalJSON(t, mustResource(t, tt.resource)) {
				t.Errorf("the original resource was modified")
			}
		})
	}
}
