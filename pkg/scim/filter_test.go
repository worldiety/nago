// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"errors"
	"testing"
)

const filterUser = `{
	"schemas": ["urn:ietf:params:scim:schemas:core:2.0:User", "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"],
	"id": "2441309d85324e7793ae",
	"externalId": "7fce0092-d52e-4f76-b727-3955bd72c939",
	"userName": "Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee",
	"name": {"familyName": "familyName", "givenName": "givenName"},
	"active": true,
	"title": "",
	"loginCount": 42,
	"emails": [
		{"value": "Test_User_11bb11bb-cc22-dd33-ee44-55ff55ff55ff@testuser.com", "type": "work", "primary": true},
		{"value": "private@home.de", "type": "home"}
	],
	"meta": {"resourceType": "User", "created": "2018-03-27T19:59:26.000Z", "lastModified": "2018-03-27T19:59:26.000Z"},
	"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User": {
		"department": "Sales",
		"employeeNumber": "701984",
		"manager": {"value": "00aa00aa-bb11-cc22-dd33-44ee44ee44ee"}
	}
}`

// entraInactiveUser has the active attribute as string, as sent by Entra without aadOptscim062020.
const entraInactiveUser = `{"id":"u2","userName":"jyoung@testuser.com","externalId":"jyoung","active":"False","manager":[{"value":"m1"}]}`

const filterGroup = `{
	"schemas": ["urn:ietf:params:scim:schemas:core:2.0:Group"],
	"id": "8c601452cc934a9ebef9",
	"displayName": "displayName",
	"members": [{"value": "u1", "display": "One"}, {"value": "u2"}]
}`

func TestFilterMatch(t *testing.T) {
	tests := []struct {
		filter   string
		resource string
		want     bool
	}{
		// Entra
		{`userName eq "Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`, filterUser, true},
		{`userName eq "test_user_00AA00AA-bb11-cc22-dd33-44ee44ee44ee"`, filterUser, true},
		{`USERNAME EQ "Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`, filterUser, true},
		{`userName eq "non-existent user"`, filterUser, false},
		{`externalId eq 7fce0092-d52e-4f76-b727-3955bd72c939`, filterUser, true},
		{`externalId eq "7FCE0092-D52E-4F76-B727-3955BD72C939"`, filterUser, false},
		{`externalId eq jyoung`, entraInactiveUser, true},
		{`id eq "2441309d85324e7793ae"`, filterUser, true},
		{`id eq "2441309D85324E7793AE"`, filterUser, false},
		{`urn:ietf:params:scim:schemas:core:2.0:User:id eq "2441309D85324E7793AE"`, filterUser, false},
		{`displayName eq "displayName"`, filterGroup, true},
		{`displayName eq "DISPLAYNAME"`, filterGroup, true},
		{`emails[type eq "work"].value eq "test_user_11bb11bb-cc22-dd33-ee44-55ff55ff55ff@testuser.com"`, filterUser, true},
		{`emails[type eq "home"].value eq "Test_User_11bb11bb-cc22-dd33-ee44-55ff55ff55ff@testuser.com"`, filterUser, false},
		{`id eq "2441309d85324e7793ae" and urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager eq "00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`, filterUser, true},
		{`id eq "2441309d85324e7793ae" and urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager eq "other"`, filterUser, false},
		{`manager eq "m1"`, entraInactiveUser, true},

		// Okta
		{`userName eq "Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee" and active eq true`, filterUser, true},
		{`userName eq "x" and active eq true`, filterUser, false},
		{`userName eq "jyoung@testuser.com" and active eq true`, entraInactiveUser, false},
		{`userName eq "jyoung@testuser.com" and active eq false`, entraInactiveUser, true},
		{`active eq "true"`, filterUser, true},

		// value paths
		{`emails[type eq "work" and value co "@testuser.com"]`, filterUser, true},
		{`emails[type eq "work" and value co "@home.de"]`, filterUser, false},
		{`emails[type eq "work"]`, filterUser, true},
		{`emails[type eq "fax"]`, filterUser, false},
		{`emails[not (type eq "work")].value eq "private@home.de"`, filterUser, true},
		{`emails[type eq "work"].primary eq true`, filterUser, true},
		{`emails[type eq "home"].primary pr`, filterUser, false},
		{`members[value eq "u2"]`, filterGroup, true},
		{`members[value eq "u3"]`, filterGroup, false},

		// multi-valued attributes
		{`emails eq "private@home.de"`, filterUser, true},
		{`emails co "nothing"`, filterUser, false},
		{`emails.value ew "@home.de"`, filterUser, true},
		{`emails.type eq "work"`, filterUser, true},
		{`members eq "u1"`, filterGroup, true},
		{`members.display sw "on"`, filterGroup, true},
		{`schemas eq "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"`, filterUser, true},

		// URN-qualified and sub-attributes
		{`urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department eq "sales"`, filterUser, true},
		{`urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:manager.value eq "00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`, filterUser, true},
		{`urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:employeeNumber pr`, filterUser, true},
		{`urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:costCenter pr`, filterUser, false},
		{`urn:ietf:params:scim:schemas:core:2.0:User:userName sw "test_"`, filterUser, true},
		{`name.givenName sw "GIV"`, filterUser, true},
		{`name.familyName co "mily"`, filterUser, true},
		{`Name.GivenName eq "givenName"`, filterUser, true},

		// presence
		{`userName pr`, filterUser, true},
		{`title pr`, filterUser, false},
		{`nickName pr`, filterUser, false},
		{`name pr`, filterUser, true},
		{`emails pr`, filterUser, true},

		// ordering
		{`meta.lastModified gt "2011-05-13T04:42:34Z"`, filterUser, true},
		{`meta.lastModified lt "2011-05-13T04:42:34Z"`, filterUser, false},
		{`meta.created ge "2018-03-27T21:59:26+02:00"`, filterUser, true},
		{`loginCount gt 40`, filterUser, true},
		{`loginCount ge 42`, filterUser, true},
		{`loginCount lt 42`, filterUser, false},
		{`loginCount le 42.0`, filterUser, true},
		{`loginCount eq 42`, filterUser, true},
		{`userName gt "a"`, filterUser, true},
		{`userName lt "a"`, filterUser, false},

		// ne and null
		{`userName ne "x"`, filterUser, true},
		{`userName ne "test_user_00aa00aa-bb11-cc22-dd33-44ee44ee44ee"`, filterUser, false},
		{`nickName ne "x"`, filterUser, true},
		{`nickName eq null`, filterUser, true},
		{`userName eq null`, filterUser, false},
		{`userName ne null`, filterUser, true},

		// logical operators and precedence
		{`not (userName eq "x")`, filterUser, true},
		{`not(active eq true)`, filterUser, false},
		{`NOT (active eq false)`, filterUser, true},
		{`userName eq "x" or active eq true`, filterUser, true},
		{`userName eq "x" OR active eq false`, filterUser, false},
		{`userName pr or active eq false and title pr`, filterUser, true},
		{`(userName pr or active eq false) and title pr`, filterUser, false},
		{`userName pr AND (title pr Or nickName pr)`, filterUser, false},
		{`not (userName eq "x") and not (title pr)`, filterUser, true},
		{`((userName pr))`, filterUser, true},
		{`userName eq "a\"b"`, filterUser, false},
	}

	resources := map[string]Resource{}
	for _, tt := range tests {
		t.Run(tt.filter, func(t *testing.T) {
			r, ok := resources[tt.resource]
			if !ok {
				r = mustResource(t, tt.resource)
				resources[tt.resource] = r
			}

			f, err := ParseFilter(tt.filter)
			if err != nil {
				t.Fatal(err)
			}

			if got := f.Match(r); got != tt.want {
				t.Errorf("Match = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseFilterErrors(t *testing.T) {
	for _, s := range []string{
		``,
		`   `,
		`userName`,
		`userName eq`,
		`userName xx "a"`,
		`userName eq "a" and`,
		`userName eq "a" or`,
		`(userName eq "a"`,
		`userName eq "a")`,
		`emails[type eq "work"`,
		`emails[type eq "work"].`,
		`emails[]`,
		`emails[type[value eq "a"] eq "b"]`,
		`userName eq "unterminated`,
		`userName eq "a" userName eq "b"`,
		`not userName eq "a"`,
		`urn:ietf:params:scim:schemas:extension:enterprise:2.0:User[value eq "a"]`,
		`name..givenName pr`,
	} {
		t.Run(s, func(t *testing.T) {
			f, err := ParseFilter(s)
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("expected an error, got filter %#v", f)
			}

			if e.Status != 400 || e.ScimType != ScimTypeInvalidFilter {
				t.Errorf("expected 400 invalidFilter, got %v", e)
			}
		})
	}
}
