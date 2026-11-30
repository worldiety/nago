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
	"testing"
)

func mustResource(t *testing.T, s string) Resource {
	t.Helper()
	r, err := ParseResource([]byte(s))
	if err != nil {
		t.Fatalf("invalid test resource %s: %v", s, err)
	}

	return r
}

func canonicalJSON(t *testing.T, v any) string {
	t.Helper()
	buf, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return string(buf)
}

const entraUser = `{
	"schemas": ["urn:ietf:params:scim:schemas:core:2.0:User", "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"],
	"id": "u1",
	"externalId": "0a21f0f2-8d2a-4f8e-bf98-7363c4aed4ef",
	"userName": "Test_User@testuser.com",
	"active": true,
	"displayName": "Old",
	"emails": [{"primary": true, "type": "work", "value": "old@testuser.com"}],
	"meta": {"resourceType": "User"},
	"name": {"formatted": "givenName familyName", "familyName": "familyName", "givenName": "givenName"},
	"roles": []
}`

const entraGroup = `{
	"schemas": ["urn:ietf:params:scim:schemas:core:2.0:Group"],
	"id": "g1",
	"externalId": "8aa1a0c0-c4c3-4bc0-b4a5-2ef676900159",
	"displayName": "displayName",
	"members": [{"value": "u1"}, {"value": "u1091"}, {"value": "7f4bc1a3-285e-48ae-8202-5accb43efb0e"}]
}`

func TestPatchApply(t *testing.T) {
	tests := []struct {
		name     string
		core     string
		resource string
		patch    string
		want     string // the expected resource, if no error is expected
		wantErr  string // the expected scimType
	}{
		// Microsoft Entra ID, default dialect (without aadOptscim062020)
		{
			name:     "entra default: disable user with string False",
			core:     SchemaUser,
			resource: `{"id":"u1","active":true}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Replace","path":"active","value":"False"}]}`,
			want:     `{"id":"u1","active":"False"}`,
		},
		{
			name:     "entra docs: disable user with Operations before schemas",
			core:     SchemaUser,
			resource: `{"id":"u1","active":true}`,
			patch:    `{"Operations":[{"op":"Replace","path":"active","value":false}],"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"]}`,
			want:     `{"id":"u1","active":false}`,
		},
		{
			name:     "entra default: add single-value string attribute",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Add","path":"nickName","value":"Babs"}]}`,
			want:     `{"id":"u1","nickName":"Babs"}`,
		},
		{
			name:     "entra default: replace multiple attributes",
			core:     SchemaUser,
			resource: entraUser,
			patch: `{
				"schemas": ["urn:ietf:params:scim:api:messages:2.0:PatchOp"],
				"Operations": [
					{"op": "Replace", "path": "displayName", "value": "Pvlo"},
					{"op": "Replace", "path": "emails[type eq \"work\"].value", "value": "TestBcwqnm@test.microsoft.com"},
					{"op": "Replace", "path": "name.givenName", "value": "Gtfd"},
					{"op": "Replace", "path": "name.familyName", "value": "Pkqf"},
					{"op": "Replace", "path": "externalId", "value": "Eqpj"},
					{"op": "Replace", "path": "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:employeeNumber", "value": "Eqpj"}
				]
			}`,
			want: `{
				"schemas": ["urn:ietf:params:scim:schemas:core:2.0:User", "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"],
				"id": "u1",
				"externalId": "Eqpj",
				"userName": "Test_User@testuser.com",
				"active": true,
				"displayName": "Pvlo",
				"emails": [{"primary": true, "type": "work", "value": "TestBcwqnm@test.microsoft.com"}],
				"meta": {"resourceType": "User"},
				"name": {"formatted": "givenName familyName", "familyName": "Pkqf", "givenName": "Gtfd"},
				"roles": [],
				"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User": {"employeeNumber": "Eqpj"}
			}`,
		},
		{
			name:     "entra docs: update user multi-valued properties",
			core:     SchemaUser,
			resource: `{"id":"u1","name":{"givenName":"givenName","familyName":"familyName"},"emails":[{"value":"a@b.de","type":"work","primary":true}]}`,
			patch: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[
				{"op":"Replace","path":"emails[type eq \"work\"].value","value":"updatedEmail@microsoft.com"},
				{"op":"Replace","path":"name.familyName","value":"updatedFamilyName"}]}`,
			want: `{"id":"u1","name":{"givenName":"givenName","familyName":"updatedFamilyName"},"emails":[{"value":"updatedEmail@microsoft.com","type":"work","primary":true}]}`,
		},
		{
			name:     "entra docs: update user single-valued property userName",
			core:     SchemaUser,
			resource: `{"id":"u1","userName":"old@testuser.com"}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Replace","path":"userName","value":"5b50642d-79fc-4410-9e90-4c077cdd1a59@testuser.com"}]}`,
			want:     `{"id":"u1","userName":"5b50642d-79fc-4410-9e90-4c077cdd1a59@testuser.com"}`,
		},
		{
			name:     "entra default: add name.givenName creates name",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"Add","path":"name.givenName","value":"Barbara"}]}`,
			want:     `{"id":"u1","name":{"givenName":"Barbara"}}`,
		},
		{
			name:     "entra default: add name.givenName keeps other sub-attributes",
			core:     SchemaUser,
			resource: `{"id":"u1","name":{"familyName":"Jensen","givenName":"Babs"}}`,
			patch:    `{"Operations":[{"op":"Add","path":"name.givenName","value":"Barbara"}]}`,
			want:     `{"id":"u1","name":{"familyName":"Jensen","givenName":"Barbara"}}`,
		},
		{
			name:     "entra docs: replace group displayName",
			core:     SchemaGroup,
			resource: entraGroup,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Replace","path":"displayName","value":"1879db59-3bdf-4490-ad68-ab880a269474updatedDisplayName"}]}`,
			want: `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:Group"],"id":"g1","externalId":"8aa1a0c0-c4c3-4bc0-b4a5-2ef676900159",
				"displayName":"1879db59-3bdf-4490-ad68-ab880a269474updatedDisplayName",
				"members":[{"value":"u1"},{"value":"u1091"},{"value":"7f4bc1a3-285e-48ae-8202-5accb43efb0e"}]}`,
		},
		{
			name:     "entra docs: add members to group without members",
			core:     SchemaGroup,
			resource: `{"id":"g1","displayName":"x"}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Add","path":"members","value":[{"$ref":null,"value":"f648f8d5ea4e4cd38e9c"}]}]}`,
			want:     `{"id":"g1","displayName":"x","members":[{"$ref":null,"value":"f648f8d5ea4e4cd38e9c"}]}`,
		},
		{
			name:     "entra default: add members appends without duplicates",
			core:     SchemaGroup,
			resource: `{"id":"g1","members":[{"value":"a"}]}`,
			patch:    `{"Operations":[{"op":"Add","path":"members","value":[{"value":"a"},{"value":"b"},{"value":"b"}]}]}`,
			want:     `{"id":"g1","members":[{"value":"a"},{"value":"b"}]}`,
		},
		{
			name:     "entra default: remove listed members only",
			core:     SchemaGroup,
			resource: entraGroup,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Remove","path":"members","value":[{"value":"u1091"}]}]}`,
			want: `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:Group"],"id":"g1","externalId":"8aa1a0c0-c4c3-4bc0-b4a5-2ef676900159","displayName":"displayName",
				"members":[{"value":"u1"},{"value":"7f4bc1a3-285e-48ae-8202-5accb43efb0e"}]}`,
		},
		{
			name:     "entra docs: remove members with $ref null",
			core:     SchemaGroup,
			resource: `{"id":"g1","members":[{"value":"f648f8d5ea4e4cd38e9c"},{"value":"other"}]}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Remove","path":"members","value":[{"$ref":null,"value":"f648f8d5ea4e4cd38e9c"}]}]}`,
			want:     `{"id":"g1","members":[{"value":"other"}]}`,
		},
		{
			name:     "entra default: remove last member unassigns members",
			core:     SchemaGroup,
			resource: `{"id":"g1","members":[{"value":"a"}]}`,
			patch:    `{"Operations":[{"op":"Remove","path":"members","value":[{"value":"a"}]}]}`,
			want:     `{"id":"g1"}`,
		},
		{
			name:     "entra default: remove unknown member is a no-op",
			core:     SchemaGroup,
			resource: `{"id":"g1","members":[{"value":"a"}]}`,
			patch:    `{"Operations":[{"op":"Remove","path":"members","value":[{"value":"zzz"}]}]}`,
			want:     `{"id":"g1","members":[{"value":"a"}]}`,
		},
		{
			name:     "entra default: URN path of the enterprise extension",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"Add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:employeeNumber","value":"701984"}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"employeeNumber":"701984"}}`,
		},
		{
			name:     "entra docs: add manager as array with unqualified path is stored as sent",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Add","path":"manager","value":[{"$ref":"http://example.com/scim/Users/00aa","value":"00aa"}]}]}`,
			want:     `{"id":"u1","manager":[{"$ref":"http://example.com/scim/Users/00aa","value":"00aa"}]}`,
		},

		// Microsoft Entra ID, aadOptscim062020 dialect
		{
			name:     "aadOptscim062020: disable user with boolean",
			core:     SchemaUser,
			resource: `{"id":"u1","active":true}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"replace","path":"active","value":false}]}`,
			want:     `{"id":"u1","active":false}`,
		},
		{
			name:     "aadOptscim062020: add single-value string attribute",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"add","path":"nickName","value":"Babs"}]}`,
			want:     `{"id":"u1","nickName":"Babs"}`,
		},
		{
			name:     "aadOptscim062020: replace multiple attributes without path",
			core:     SchemaUser,
			resource: entraUser,
			patch: `{
				"schemas": ["urn:ietf:params:scim:api:messages:2.0:PatchOp"],
				"Operations": [
					{"op": "replace", "path": "emails[type eq \"work\"].value", "value": "TestMhvaes@test.microsoft.com"},
					{"op": "replace", "value": {
						"displayName": "Bjfe",
						"name.givenName": "Kkom",
						"name.familyName": "Unua",
						"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:employeeNumber": "Aklq"
					}}
				]
			}`,
			want: `{
				"schemas": ["urn:ietf:params:scim:schemas:core:2.0:User", "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"],
				"id": "u1",
				"externalId": "0a21f0f2-8d2a-4f8e-bf98-7363c4aed4ef",
				"userName": "Test_User@testuser.com",
				"active": true,
				"displayName": "Bjfe",
				"emails": [{"primary": true, "type": "work", "value": "TestMhvaes@test.microsoft.com"}],
				"meta": {"resourceType": "User"},
				"name": {"formatted": "givenName familyName", "familyName": "Unua", "givenName": "Kkom"},
				"roles": [],
				"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User": {"employeeNumber": "Aklq"}
			}`,
		},
		{
			name:     "aadOptscim062020: pathless value path and URN department",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"type":"home","value":"h@x.de"}]}`,
			patch: `{"Operations":[{"op":"add","value":{
				"emails[type eq \"work\"].value":"w@x.de",
				"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department":"Sales"}}]}`,
			want: `{"id":"u1","emails":[{"type":"home","value":"h@x.de"},{"type":"work","value":"w@x.de"}],
				"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales"}}`,
		},
		{
			name:     "aadOptscim062020: remove member by value filter",
			core:     SchemaGroup,
			resource: entraGroup,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"remove","path":"members[value eq \"7f4bc1a3-285e-48ae-8202-5accb43efb0e\"]"}]}`,
			want: `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:Group"],"id":"g1","externalId":"8aa1a0c0-c4c3-4bc0-b4a5-2ef676900159","displayName":"displayName",
				"members":[{"value":"u1"},{"value":"u1091"}]}`,
		},
		{
			name:     "lower-case operations key is accepted",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"operations":[{"op":"add","path":"title","value":"Boss"}]}`,
			want:     `{"id":"u1","title":"Boss"}`,
		},
		{
			name:     "op is case-insensitive",
			core:     SchemaUser,
			resource: `{"id":"u1","title":"x","nickName":"y"}`,
			patch:    `{"Operations":[{"op":"ADD","path":"locale","value":"de-DE"},{"op":"rEpLaCe","path":"title","value":"Boss"},{"op":"REMOVE","path":"nickName"}]}`,
			want:     `{"id":"u1","title":"Boss","locale":"de-DE"}`,
		},

		// Okta
		{
			name:     "okta: deactivate user without path",
			core:     SchemaUser,
			resource: `{"id":"u1","active":true,"userName":"a"}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"replace","value":{"active":false}}]}`,
			want:     `{"id":"u1","active":false,"userName":"a"}`,
		},
		{
			name:     "okta: rename group with its id in the value",
			core:     SchemaGroup,
			resource: `{"id":"g1","displayName":"old"}`,
			patch:    `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"replace","value":{"id":"g1","displayName":"Test SCIMv2"}}]}`,
			want:     `{"id":"g1","displayName":"Test SCIMv2"}`,
		},
		{
			name:     "okta: add members with display",
			core:     SchemaGroup,
			resource: `{"id":"g1","members":[]}`,
			patch:    `{"Operations":[{"op":"add","path":"members","value":[{"value":"u1","display":"a@b.de"}]}]}`,
			want:     `{"id":"g1","members":[{"value":"u1","display":"a@b.de"}]}`,
		},
		{
			name:     "pathless add of the extension object merges",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales","costCenter":"4130"}}`,
			patch:    `{"Operations":[{"op":"add","value":{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Marketing"}}}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Marketing","costCenter":"4130"}}`,
		},

		// clearing
		{
			name:     "empty string clears the attribute",
			core:     SchemaUser,
			resource: `{"id":"u1","title":"Boss"}`,
			patch:    `{"Operations":[{"op":"Replace","path":"title","value":""}]}`,
			want:     `{"id":"u1"}`,
		},
		{
			name:     "null clears the attribute",
			core:     SchemaUser,
			resource: `{"id":"u1","title":"Boss"}`,
			patch:    `{"Operations":[{"op":"Add","path":"title","value":null}]}`,
			want:     `{"id":"u1"}`,
		},
		{
			name:     "null and empty string in a pathless object clear",
			core:     SchemaUser,
			resource: `{"id":"u1","title":"Boss","nickName":"Babs","name":{"givenName":"Barbara","familyName":"Jensen"}}`,
			patch:    `{"Operations":[{"op":"replace","value":{"title":null,"nickName":"","name.givenName":""}}]}`,
			want:     `{"id":"u1","name":{"familyName":"Jensen"}}`,
		},
		{
			name:     "empty string clears a URN-qualified extension attribute",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales","division":"X"}}`,
			patch:    `{"Operations":[{"op":"Replace","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department","value":""}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"division":"X"}}`,
		},
		{
			name:     "clearing an absent attribute is a no-op",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"Replace","path":"name.givenName","value":null}]}`,
			want:     `{"id":"u1"}`,
		},

		// manager
		{
			name:     "manager as string id",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"Add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager","value":"m1"}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":"m1"}}`,
		},
		{
			name:     "manager as object replaces string as sent",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":"m1"}}`,
			patch:    `{"Operations":[{"op":"replace","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager","value":{"value":"m2"}}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":{"value":"m2"}}}`,
		},
		{
			name:     "manager object is not merged",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":{"value":"m1","displayName":"Old Boss"}}}`,
			patch:    `{"Operations":[{"op":"add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager","value":{"value":"m2"}}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":{"value":"m2"}}}`,
		},
		{
			name:     "manager as array is not appended",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":[{"value":"m1"}]}}`,
			patch:    `{"Operations":[{"op":"Add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager","value":[{"$ref":null,"value":"m2"}]}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":[{"$ref":null,"value":"m2"}]}}`,
		},
		{
			name:     "remove manager with matching value",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":"m1","department":"Sales"}}`,
			patch:    `{"Operations":[{"op":"Remove","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager","value":[{"$ref":null,"value":"m1"}]}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales"}}`,
		},
		{
			name:     "remove manager with other value is a no-op",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":{"value":"m1"}}}`,
			patch:    `{"Operations":[{"op":"Remove","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager","value":[{"value":"m9"}]}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":{"value":"m1"}}}`,
		},
		{
			name:     "remove manager without value",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"manager":{"value":"m1"}}}`,
			patch:    `{"Operations":[{"op":"remove","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager"}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{}}`,
		},

		// value paths
		{
			name:     "value path without match creates the element",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"type":"home","value":"h@y.de"}]}`,
			patch:    `{"Operations":[{"op":"Replace","path":"emails[type eq \"work\"].value","value":"x@y.de"}]}`,
			want:     `{"id":"u1","emails":[{"type":"home","value":"h@y.de"},{"type":"work","value":"x@y.de"}]}`,
		},
		{
			name:     "value path on absent attribute creates the attribute",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"Add","path":"addresses[type eq \"work\"].postalCode","value":"26121"}]}`,
			want:     `{"id":"u1","addresses":[{"type":"work","postalCode":"26121"}]}`,
		},
		{
			name:     "value path with and creates the element from all eq conditions",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"add","path":"phoneNumbers[type eq \"work\" and primary eq true].value","value":"+49 441 1234"}]}`,
			want:     `{"id":"u1","phoneNumbers":[{"type":"work","primary":true,"value":"+49 441 1234"}]}`,
		},
		{
			name:     "value path matches case-insensitively",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"type":"Work","value":"old@y.de"}]}`,
			patch:    `{"Operations":[{"op":"Replace","path":"emails[type eq \"work\"].Value","value":"new@y.de"}]}`,
			want:     `{"id":"u1","emails":[{"type":"Work","value":"new@y.de"}]}`,
		},
		{
			name:     "value path add merges into the matching element",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"type":"work","value":"w@y.de"},{"type":"home","value":"h@y.de"}]}`,
			patch:    `{"Operations":[{"op":"add","path":"emails[type eq \"work\"]","value":{"primary":true}}]}`,
			want:     `{"id":"u1","emails":[{"type":"work","value":"w@y.de","primary":true},{"type":"home","value":"h@y.de"}]}`,
		},
		{
			name:     "value path replace replaces the matching element",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"type":"work","value":"w@y.de","primary":true}]}`,
			patch:    `{"Operations":[{"op":"replace","path":"emails[type eq \"work\"]","value":{"value":"n@y.de"}}]}`,
			want:     `{"id":"u1","emails":[{"type":"work","value":"n@y.de"}]}`,
		},
		{
			name:     "remove on non-matching value path is a no-op",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"type":"work","value":"w@y.de"}]}`,
			patch:    `{"Operations":[{"op":"remove","path":"emails[type eq \"home\"]"},{"op":"remove","path":"phoneNumbers[type eq \"fax\"].value"}]}`,
			want:     `{"id":"u1","emails":[{"type":"work","value":"w@y.de"}]}`,
		},
		{
			name:     "remove value path sub-attribute",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"type":"work","value":"w@y.de"},{"type":"home","value":"h@y.de"}]}`,
			patch:    `{"Operations":[{"op":"remove","path":"emails[type eq \"work\"].value"}]}`,
			want:     `{"id":"u1","emails":[{"type":"work"},{"type":"home","value":"h@y.de"}]}`,
		},
		{
			name:     "empty string on value path removes the sub-attribute",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"type":"work","value":"w@y.de"}]}`,
			patch:    `{"Operations":[{"op":"Replace","path":"emails[type eq \"work\"].value","value":""}]}`,
			want:     `{"id":"u1","emails":[{"type":"work"}]}`,
		},

		// multi-valued and complex attributes
		{
			name:     "add to multi-valued attribute appends",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"value":"a@y.de"}]}`,
			patch:    `{"Operations":[{"op":"add","path":"emails","value":[{"value":"b@y.de","type":"home"},{"value":"a@y.de"}]}]}`,
			want:     `{"id":"u1","emails":[{"value":"a@y.de"},{"value":"b@y.de","type":"home"}]}`,
		},
		{
			name:     "add of a single object to a multi-valued attribute appends it",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"add","path":"emails","value":{"value":"b@y.de"}}]}`,
			want:     `{"id":"u1","emails":[{"value":"b@y.de"}]}`,
		},
		{
			name:     "add to schemas does not duplicate",
			core:     SchemaUser,
			resource: `{"id":"u1","schemas":["urn:ietf:params:scim:schemas:core:2.0:User"]}`,
			patch:    `{"Operations":[{"op":"add","path":"schemas","value":["urn:ietf:params:scim:schemas:core:2.0:User","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"]}]}`,
			want:     `{"id":"u1","schemas":["urn:ietf:params:scim:schemas:core:2.0:User","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"]}`,
		},
		{
			name:     "replace of multi-valued attribute replaces the whole list",
			core:     SchemaGroup,
			resource: `{"id":"g1","members":[{"value":"a"},{"value":"b"}]}`,
			patch:    `{"Operations":[{"op":"replace","path":"members","value":[{"value":"c"}]}]}`,
			want:     `{"id":"g1","members":[{"value":"c"}]}`,
		},
		{
			name:     "remove of multi-valued attribute without filter removes it",
			core:     SchemaGroup,
			resource: `{"id":"g1","members":[{"value":"a"},{"value":"b"}]}`,
			patch:    `{"Operations":[{"op":"remove","path":"members"}]}`,
			want:     `{"id":"g1"}`,
		},
		{
			name:     "add of object to complex attribute merges",
			core:     SchemaUser,
			resource: `{"id":"u1","name":{"familyName":"Jensen","givenName":"Babs"}}`,
			patch:    `{"Operations":[{"op":"add","path":"name","value":{"givenName":"Barbara","middleName":"Jane"}}]}`,
			want:     `{"id":"u1","name":{"familyName":"Jensen","givenName":"Barbara","middleName":"Jane"}}`,
		},
		{
			name:     "replace of object to complex attribute merges",
			core:     SchemaUser,
			resource: `{"id":"u1","name":{"familyName":"Jensen","givenName":"Babs"}}`,
			patch:    `{"Operations":[{"op":"replace","path":"name","value":{"givenName":"Barbara"}}]}`,
			want:     `{"id":"u1","name":{"familyName":"Jensen","givenName":"Barbara"}}`,
		},
		{
			name:     "sub-attribute of all elements without filter",
			core:     SchemaUser,
			resource: `{"id":"u1","emails":[{"value":"a@y.de"},{"value":"b@y.de"}]}`,
			patch:    `{"Operations":[{"op":"replace","path":"emails.primary","value":false}]}`,
			want:     `{"id":"u1","emails":[{"value":"a@y.de","primary":false},{"value":"b@y.de","primary":false}]}`,
		},

		// URN paths
		{
			name:     "URN path of the core schema addresses a top-level attribute",
			core:     SchemaUser,
			resource: `{"id":"u1","userName":"a"}`,
			patch:    `{"Operations":[{"op":"replace","path":"urn:ietf:params:scim:schemas:core:2.0:User:userName","value":"b"}]}`,
			want:     `{"id":"u1","userName":"b"}`,
		},
		{
			name:     "URN path of the core schema with a dotted attribute",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"add","path":"urn:ietf:params:scim:schemas:core:2.0:User:name.givenName","value":"Barbara"}]}`,
			want:     `{"id":"u1","name":{"givenName":"Barbara"}}`,
		},
		{
			name:     "URN path of the extension object itself merges",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales"}}`,
			patch:    `{"Operations":[{"op":"add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User","value":{"division":"North"}}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales","division":"North"}}`,
		},
		{
			name:     "URN path of a custom extension listed in schemas",
			core:     SchemaUser,
			resource: `{"id":"u1","schemas":["urn:ietf:params:scim:schemas:core:2.0:User","urn:example:custom:2.0:User"]}`,
			patch:    `{"Operations":[{"op":"add","path":"urn:example:custom:2.0:User:costCode","value":"7"},{"op":"add","path":"urn:example:custom:2.0:User","value":{"badge":"b1"}}]}`,
			want:     `{"id":"u1","schemas":["urn:ietf:params:scim:schemas:core:2.0:User","urn:example:custom:2.0:User"],"urn:example:custom:2.0:User":{"costCode":"7","badge":"b1"}}`,
		},
		{
			name:     "URN prefix matches an existing extension key case-insensitively",
			core:     SchemaUser,
			resource: `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:user":{"department":"Sales"}}`,
			patch:    `{"Operations":[{"op":"add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:Department","value":"Marketing"}]}`,
			want:     `{"id":"u1","urn:ietf:params:scim:schemas:extension:enterprise:2.0:user":{"department":"Marketing"}}`,
		},

		// case-insensitive names
		{
			name:     "existing keys are matched case-insensitively",
			core:     SchemaUser,
			resource: `{"id":"u1","userName":"a","name":{"givenName":"x"}}`,
			patch:    `{"Operations":[{"op":"replace","path":"UserName","value":"b"},{"op":"replace","value":{"NAME.GIVENNAME":"y","Username":"c"}}]}`,
			want:     `{"id":"u1","userName":"c","name":{"givenName":"y"}}`,
		},

		// server-managed attributes
		{
			name:     "meta is ignored",
			core:     SchemaUser,
			resource: `{"id":"u1","meta":{"resourceType":"User"}}`,
			patch:    `{"Operations":[{"op":"replace","path":"meta.resourceType","value":"Group"},{"op":"replace","value":{"meta":{"version":"1"}}},{"op":"remove","path":"meta"}]}`,
			want:     `{"id":"u1","meta":{"resourceType":"User"}}`,
		},
		{
			name:     "changing the id fails",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"replace","value":{"id":"u2"}}]}`,
			wantErr:  ScimTypeMutability,
		},
		{
			name:     "removing the id fails",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"remove","path":"id"}]}`,
			wantErr:  ScimTypeMutability,
		},

		// errors
		{
			name:     "remove without path",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"remove"}]}`,
			wantErr:  ScimTypeNoTarget,
		},
		{
			name:     "invalid path",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"add","path":"emails[type eq \"work\"","value":"x"}]}`,
			wantErr:  ScimTypeInvalidPath,
		},
		{
			name:     "invalid attribute name",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"add","path":"name..givenName","value":"x"}]}`,
			wantErr:  ScimTypeInvalidPath,
		},
		{
			name:     "sub-attribute of a scalar",
			core:     SchemaUser,
			resource: `{"id":"u1","userName":"a"}`,
			patch:    `{"Operations":[{"op":"add","path":"userName.first","value":"x"}]}`,
			wantErr:  ScimTypeInvalidPath,
		},
		{
			name:     "value filter on a single-valued attribute",
			core:     SchemaUser,
			resource: `{"id":"u1","userName":"a"}`,
			patch:    `{"Operations":[{"op":"add","path":"userName[value eq \"a\"].x","value":"x"}]}`,
			wantErr:  ScimTypeInvalidPath,
		},
		{
			name:     "pathless value must be an object",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"replace","value":"x"}]}`,
			wantErr:  ScimTypeInvalidValue,
		},
		{
			name:     "add without value",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"add","path":"title"}]}`,
			wantErr:  ScimTypeInvalidValue,
		},
		{
			name:     "value path without sub-attribute requires an object",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"add","path":"emails[type eq \"work\"]","value":"x@y.de"}]}`,
			wantErr:  ScimTypeInvalidValue,
		},
		{
			name:     "invalid key in pathless value",
			core:     SchemaUser,
			resource: `{"id":"u1"}`,
			patch:    `{"Operations":[{"op":"add","value":{"emails[":"x"}}]}`,
			wantErr:  ScimTypeInvalidPath,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := ParsePatch([]byte(tt.patch))
			if err != nil {
				t.Fatalf("ParsePatch: %v", err)
			}

			r := mustResource(t, tt.resource)
			err = req.Apply(r, tt.core)
			if tt.wantErr != "" {
				var e *Error
				if !errors.As(err, &e) {
					t.Fatalf("expected *Error with scimType %q, got %v", tt.wantErr, err)
				}

				if e.Status != 400 || e.ScimType != tt.wantErr {
					t.Fatalf("expected 400 %s, got %v", tt.wantErr, e)
				}

				return
			}

			if err != nil {
				t.Fatalf("Apply: %v", err)
			}

			if got, want := canonicalJSON(t, r), canonicalJSON(t, mustResource(t, tt.want)); got != want {
				t.Errorf("unexpected result\ngot:  %s\nwant: %s", got, want)
			}
		})
	}
}

func TestPatchActiveBoolLenient(t *testing.T) {
	for _, patch := range []string{
		`{"Operations":[{"op":"Replace","path":"active","value":"False"}]}`,
		`{"Operations":[{"op":"replace","path":"active","value":false}]}`,
		`{"Operations":[{"op":"replace","value":{"active":"false"}}]}`,
	} {
		r := mustResource(t, `{"id":"u1","active":true}`)
		req, err := ParsePatch([]byte(patch))
		if err != nil {
			t.Fatal(err)
		}

		if err := req.Apply(r, SchemaUser); err != nil {
			t.Fatal(err)
		}

		v, _ := r.Get("active")
		if active, ok := Bool(v); !ok || active {
			t.Errorf("%s: expected active to be false, got %#v", patch, v)
		}
	}
}

func TestPatchManagerShapes(t *testing.T) {
	for _, value := range []string{`"m1"`, `{"value":"m1"}`, `[{"$ref":"https://x/Users/m1","value":"m1"}]`} {
		r := mustResource(t, `{"id":"u1"}`)
		req, err := ParsePatch([]byte(`{"Operations":[{"op":"Add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager","value":` + value + `}]}`))
		if err != nil {
			t.Fatal(err)
		}

		if err := req.Apply(r, SchemaUser); err != nil {
			t.Fatal(err)
		}

		v, ok := r.Get("urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager")
		if !ok {
			t.Fatalf("%s: manager not found", value)
		}

		if got := canonicalJSON(t, v); got != canonicalJSON(t, json.RawMessage(value)) {
			t.Errorf("manager not stored as sent: got %s, want %s", got, value)
		}

		if id, ok := ReferenceValue(v); !ok || id != "m1" {
			t.Errorf("%s: ReferenceValue = %q, %v", value, id, ok)
		}
	}
}

func TestPatchApplyToCloneOnError(t *testing.T) {
	r := mustResource(t, `{"id":"u1","title":"a"}`)
	req, err := ParsePatch([]byte(`{"Operations":[{"op":"replace","path":"title","value":"b"},{"op":"remove"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	c := r.Clone()
	err = req.Apply(c, SchemaUser)
	var e *Error
	if !errors.As(err, &e) || e.ScimType != ScimTypeNoTarget {
		t.Fatalf("expected noTarget, got %v", err)
	}

	if r.String("title") != "a" {
		t.Errorf("original resource was modified")
	}

	if c.String("title") != "b" {
		t.Errorf("expected the first operation to be applied to the clone")
	}
}

func TestPatchAliasing(t *testing.T) {
	// the same value applied to multiple matching elements must not be shared
	r := mustResource(t, `{"id":"u1","emails":[{"type":"work","value":"a"},{"type":"work","value":"b"}]}`)
	req, err := ParsePatch([]byte(`{"Operations":[{"op":"replace","path":"emails[type eq \"work\"]","value":{"value":"c","x":{"y":1}}}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if err := req.Apply(r, SchemaUser); err != nil {
		t.Fatal(err)
	}

	emails := r["emails"].([]any)
	emails[0].(map[string]any)["x"].(map[string]any)["y"] = 2
	if v := emails[1].(map[string]any)["x"].(map[string]any)["y"]; v != json.Number("1") {
		t.Errorf("elements share their value: %v", v)
	}
}

func TestParsePatch(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		wantErr bool
		wantOps int
	}{
		{name: "entra", data: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Add","path":"members","value":[{"value":"a"}]}]}`, wantOps: 1},
		{name: "lower-case operations", data: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"operations":[{"op":"remove","path":"x"},{"op":"add","path":"y","value":1}]}`, wantOps: 2},
		{name: "no operations", data: `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"]}`},
		{name: "invalid JSON", data: `{"Operations":[`, wantErr: true},
		{name: "not an object", data: `[]`, wantErr: true},
		{name: "unsupported op", data: `{"Operations":[{"op":"move","path":"x"}]}`, wantErr: true},
		{name: "missing op", data: `{"Operations":[{"path":"x"}]}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := ParsePatch([]byte(tt.data))
			if tt.wantErr {
				var e *Error
				if !errors.As(err, &e) || e.Status != 400 || e.ScimType != ScimTypeInvalidSyntax {
					t.Fatalf("expected 400 invalidSyntax, got %v", err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if len(req.Operations) != tt.wantOps {
				t.Errorf("expected %d operations, got %d", tt.wantOps, len(req.Operations))
			}
		})
	}
}
