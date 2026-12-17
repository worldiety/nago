// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgscim_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/scim"
	cfgscim "go.wdy.de/nago/application/scim/cfg"
	"go.wdy.de/nago/application/token"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/proto"
)

type client struct {
	t     *testing.T
	base  string
	token string
}

func (c client) do(method, path string, body string) (int, map[string]any, http.Header) {
	c.t.Helper()

	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}

	req, err := http.NewRequest(method, c.base+"/scim/v2"+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}

	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	req.Header.Set("Content-Type", "application/scim+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}

	defer resp.Body.Close()
	buf, _ := io.ReadAll(resp.Body)

	var res map[string]any
	if len(bytes.TrimSpace(buf)) > 0 {
		if err := json.Unmarshal(buf, &res); err != nil {
			c.t.Fatalf("invalid json %q: %v", buf, err)
		}
	}

	return resp.StatusCode, res, resp.Header
}

func (c client) expect(want int, method, path, body string) map[string]any {
	c.t.Helper()

	got, res, _ := c.do(method, path, body)
	if got != want {
		c.t.Fatalf("%s %s: expected %d, got %d: %v", method, path, want, got, res)
	}

	return res
}

func setup(t *testing.T) (client, *application.Configurator) {
	t.Helper()

	var cfg *application.Configurator
	base := nagotest.Serve(t, func(c *application.Configurator) {
		cfg = c
		c.SetApplicationID("de.worldiety.scimtest")
		if _, err := cfgscim.Enable(c, cfgscim.Options{}); err != nil {
			t.Fatal(err)
		}
	})

	tokens := std.Must(cfg.TokenManagement())
	_, plaintext, err := tokens.UseCases.Create(user.SU(), token.CreationData{Name: "scim", Permissions: []permission.ID{scim.PermProvision}})
	if err != nil {
		t.Fatal(err)
	}

	return client{t: t, base: base, token: string(plaintext)}, cfg
}

// closeButton is the X of a dialog, the only button without a label on the page.
var closeButton = nagotest.Where("close button", func(n nagotest.Node) bool {
	btn, ok := n.Component.(*proto.Stack)
	return ok && btn.Action != 0 && btn.AccessibilityLabel == ""
})

// TestTokenDialogCopiesToken copies the token, which the dialog shows only once, and checks, that the next token is not
// shown as copied already.
func TestTokenDialogCopiesToken(t *testing.T) {
	app := nagotest.New(t, func(c *application.Configurator) {
		c.SetApplicationID("de.worldiety.scimtest")
		std.Must(cfgscim.Enable(c, cfgscim.Options{}))
	})

	w := app.Open(t, user.SU(), "admin/scim")

	var last string
	for range 2 {
		w.Click(w.Find(nagotest.Text("Token erzeugen")))

		field, ok := w.Find(nagotest.Label("Geheimes Token")).Node().Component.(*proto.TextField)
		if !ok || field.Value == "" || string(field.Value) == last {
			t.Fatalf("expected a new token, got %+v", field)
		}

		last = string(field.Value)
		if w.Clipboard() == last {
			t.Fatal("the token must not be copied unasked")
		}

		w.FindAll(nagotest.Text("Kopiert")).None()
		w.Click(w.Find(nagotest.Text("Kopieren")))
		w.Find(nagotest.Text("Kopiert")).Exactly(1)

		if got := w.Clipboard(); got != last {
			t.Fatalf("expected %q in the clipboard, got %q", last, got)
		}

		w.Click(w.Find(closeButton))
		w.FindAll(nagotest.Label("Geheimes Token")).None()
	}
}

func filter(s string) string {
	return "?filter=" + url.QueryEscape(s)
}

// TestEntraFlow runs the requests, which Microsoft Entra ID sends, against a real server: the test connection, the
// takeover of an existing password account, both PATCH dialects, groups and the deprovisioning.
func TestEntraFlow(t *testing.T) {
	c, cfg := setup(t)
	users := std.Must(cfg.UserManagement()).UseCases
	rdb := std.Must(cfg.RDB())
	su := user.SU()

	// without a token nothing is answered
	if status, _, _ := (client{t: t, base: c.base}).do(http.MethodGet, "/Users", ""); status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", status)
	}

	// "Verbindung testen"
	res := c.expect(http.StatusOK, http.MethodGet, "/Users"+filter(`userName eq "8a1b1f2c-1111-4f2b-9c33-000000000000"`), "")
	if res["totalResults"] != 0.0 || len(res["Resources"].([]any)) != 0 {
		t.Fatalf("expected an empty list, got %v", res)
	}

	c.expect(http.StatusOK, http.MethodGet, "/ServiceProviderConfig", "")

	existing := std.Must(users.Create(su, user.ShortRegistrationUser{
		Firstname: "Anna", Lastname: "Alt", Email: "anna@firma.de",
		Password: "Sup3r-Geheim!2026", PasswordRepeated: "Sup3r-Geheim!2026", Verified: true,
	}))

	body := `{
		"schemas": ["urn:ietf:params:scim:schemas:core:2.0:User", "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"],
		"externalId": "anna",
		"userName": "anna@firma.onmicrosoft.com",
		"active": true,
		"emails": [{"primary": true, "type": "work", "value": "Anna@Firma.de"}],
		"name": {"formatted": "Anna Muster", "familyName": "Muster", "givenName": "Anna"},
		"title": "Vertrieb",
		"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User": {"department": "Sales"}
	}`

	status, created, header := c.do(http.MethodPost, "/Users", body)
	if status != http.StatusCreated || created["id"] != string(existing.ID) || !strings.HasSuffix(header.Get("Location"), "/scim/v2/Users/"+string(existing.ID)) {
		t.Fatalf("the existing account must be taken over: %d %v %v", status, created, header)
	}

	usr := std.Must(users.FindByID(su, existing.ID)).Unwrap()
	if !usr.Provisioned || usr.Contact.Lastname != "Muster" || usr.Contact.Position != "Vertrieb" || len(usr.PasswordHash) == 0 {
		t.Fatalf("unexpected account: %+v", usr)
	}

	// the values come back exactly as sent, otherwise Entra would patch them in every cycle
	res = c.expect(http.StatusOK, http.MethodGet, "/Users"+filter(`userName eq "ANNA@firma.onmicrosoft.com"`), "")
	found := res["Resources"].([]any)[0].(map[string]any)
	if found["id"] != string(existing.ID) || found["emails"].([]any)[0].(map[string]any)["value"] != "Anna@Firma.de" || found["active"] != true {
		t.Fatalf("unexpected resource: %v", found)
	}

	c.expect(http.StatusConflict, http.MethodPost, "/Users", body)

	// the default dialect deactivates with a string
	c.expect(http.StatusOK, http.MethodPatch, "/Users/"+string(existing.ID), `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Replace","path":"active","value":"False"}]}`)
	usr = std.Must(users.FindByID(su, existing.ID)).Unwrap()
	if usr.Enabled() || usr.DeleteAt.Before(time.Now().Add(29*24*time.Hour)) {
		t.Fatalf("the account must be disabled and marked for deletion: %+v", usr)
	}

	// the aadOptscim062020 dialect reactivates with a pathless replace
	c.expect(http.StatusOK, http.MethodPatch, "/Users/"+string(existing.ID), `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"replace","value":{"active":true,"name.familyName":"Neu"}}]}`)
	usr = std.Must(users.FindByID(su, existing.ID)).Unwrap()
	if !usr.Enabled() || !usr.DeleteAt.IsZero() || usr.Contact.Lastname != "Neu" {
		t.Fatalf("the account must be active again: %+v", usr)
	}

	// groups
	status, grp, _ := c.do(http.MethodPost, "/Groups", `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:Group"],"externalId":"g-1","displayName":"Vertrieb","members":[{"value":"`+string(existing.ID)+`"}]}`)
	if status != http.StatusCreated {
		t.Fatalf("expected 201, got %d %v", status, grp)
	}

	gid := group.ID(grp["id"].(string))
	if !std.Must(std.Must(cfg.GroupManagement()).UseCases.FindByID(su, gid)).Unwrap().Provisioned {
		t.Fatal("the group must be provisioned")
	}

	isMember := func() bool {
		ok, err := rdb.Contains(rebac.Triple{
			Source:   rebac.Entity{Namespace: group.Namespace, Instance: rebac.Instance(gid)},
			Relation: rebac.Member,
			Target:   rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(existing.ID)},
		})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if !isMember() {
		t.Fatal("the account must be a member of the group")
	}

	res = c.expect(http.StatusOK, http.MethodGet, "/Groups"+filter(`displayName eq "Vertrieb"`)+"&excludedAttributes=members", "")
	if g := res["Resources"].([]any)[0].(map[string]any); g["id"] != string(gid) || g["members"] != nil {
		t.Fatalf("unexpected group: %v", g)
	}

	c.expect(http.StatusNoContent, http.MethodPatch, "/Groups/"+string(gid), `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Remove","path":"members","value":[{"value":"`+string(existing.ID)+`"}]}]}`)
	if isMember() {
		t.Fatal("the member must be removed")
	}

	c.expect(http.StatusNoContent, http.MethodPatch, "/Groups/"+string(gid), `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"add","path":"members","value":[{"value":"`+string(existing.ID)+`"},{"value":"other-group","type":"Group"}]}]}`)
	if !isMember() {
		t.Fatal("the member must be added again, the nested group ignored")
	}

	// deprovisioning
	c.expect(http.StatusNoContent, http.MethodDelete, "/Users/"+string(existing.ID), "")
	c.expect(http.StatusNotFound, http.MethodGet, "/Users/"+string(existing.ID), "")
	usr = std.Must(users.FindByID(su, existing.ID)).Unwrap()
	if usr.Provisioned || usr.Enabled() || usr.DeleteAt.IsZero() {
		t.Fatalf("the account must be released, disabled and marked: %+v", usr)
	}

	c.expect(http.StatusNoContent, http.MethodDelete, "/Groups/"+string(gid), "")
	if std.Must(std.Must(cfg.GroupManagement()).UseCases.FindByID(su, gid)).IsSome() {
		t.Fatal("the group must be deleted")
	}
}

// TestObjectIDConflict covers the matching by the object id and the refusal of an account, which belongs to another
// identity of the identity provider.
func TestObjectIDConflict(t *testing.T) {
	c, cfg := setup(t)
	users := std.Must(cfg.UserManagement()).UseCases
	su := user.SU()

	sets := std.Must(cfg.SettingsManagement()).UseCases
	if err := sets.StoreGlobal(su, scim.Settings{ExternalIDIsObjectID: true}); err != nil {
		t.Fatal(err)
	}

	// signed in by the login service before, with another object id
	std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{ID: "object-old", Email: "ben@firma.de", Firstname: "Ben"}, nil))

	status, res, _ := c.do(http.MethodPost, "/Users", `{"userName":"ben@firma.de","externalId":"object-new","emails":[{"type":"work","value":"ben@firma.de"}],"active":true}`)
	if status != http.StatusConflict || res["scimType"] != "uniqueness" {
		t.Fatalf("expected a conflict, got %d %v", status, res)
	}

	management := std.Must(cfgscim.Enable(cfg, cfgscim.Options{}))
	if conflicts := management.UseCases.Status.Conflicts(); len(conflicts) != 1 || conflicts[0].UserName != "ben@firma.de" {
		t.Fatalf("the conflict must be shown: %v", conflicts)
	}

	// a new person gets a new account, which the single sign-on finds by its object id
	res = c.expect(http.StatusCreated, http.MethodPost, "/Users", `{"userName":"clara@firma.de","externalId":"object-clara","emails":[{"type":"work","value":"clara@firma.de"}],"active":true}`)
	id := std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{ID: "object-clara", Email: "clara.neu@firma.de", Firstname: "Clara"}, nil))
	if string(id) != res["id"] {
		t.Fatalf("the single sign-on must find the provisioned account by its object id: %s != %v", id, res["id"])
	}
}

// TestGroupMembersMustBeProvisioned covers, that a directory can put only provisioned accounts into a group, and that
// a PUT on a deleted account is answered with 404.
func TestGroupMembersMustBeProvisioned(t *testing.T) {
	c, cfg := setup(t)
	users := std.Must(cfg.UserManagement()).UseCases
	rdb := std.Must(cfg.RDB())
	su := user.SU()

	local := std.Must(users.MergeSingleSignOnUser(user.SingleSignOnUser{Email: "local@firma.de", Firstname: "Lokal"}, nil))
	provisioned := c.expect(http.StatusCreated, http.MethodPost, "/Users", `{"userName":"pia@firma.de","emails":[{"type":"work","value":"pia@firma.de"}],"active":true}`)["id"].(string)

	grp := c.expect(http.StatusCreated, http.MethodPost, "/Groups", `{"displayName":"Team","members":[{"value":"`+string(local)+`"},{"value":"`+provisioned+`"}]}`)
	members := grp["members"].([]any)
	if len(members) != 1 || members[0].(map[string]any)["value"] != provisioned {
		t.Fatalf("only the provisioned account may be a member: %v", members)
	}

	ok := std.Must(rdb.Contains(rebac.Triple{
		Source:   rebac.Entity{Namespace: group.Namespace, Instance: rebac.Instance(grp["id"].(string))},
		Relation: rebac.Member,
		Target:   rebac.Entity{Namespace: user.Namespace, Instance: rebac.Instance(local)},
	}))
	if ok {
		t.Fatal("the local account must not be a member")
	}

	if err := users.Delete(su, user.ID(provisioned)); err != nil {
		t.Fatal(err)
	}

	c.expect(http.StatusNotFound, http.MethodPut, "/Users/"+provisioned, `{"userName":"pia@firma.de","emails":[{"type":"work","value":"pia@firma.de"}],"active":true}`)
}
