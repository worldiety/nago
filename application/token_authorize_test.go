// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.wdy.de/nago/application"
	"go.wdy.de/nago/application/mail"
	"go.wdy.de/nago/application/permission"
	uisession "go.wdy.de/nago/application/session/ui"
	"go.wdy.de/nago/application/token"
	httptoken "go.wdy.de/nago/application/token/http"
	uitoken "go.wdy.de/nago/application/token/ui"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/application/user/tplmail"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/nagotest"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/xtime"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui"
)

const (
	tokenUserMail = "alice@example.com"
	tokenUserPwd  = "Sup3r-Geheim!2026"
)

// configureTokens configures an application with the token management and an account with the permissions.
func configureTokens(t *testing.T, cfg *application.Configurator, perms ...permission.ID) (application.TokenManagement, user.ID) {
	t.Helper()
	cfg.SetApplicationID("de.worldiety.tokenauthorizetest")
	cfg.SetName("Testanwendung")
	if err := cfg.StandardSystems(); err != nil {
		t.Fatal(err)
	}

	tokens := std.Must(cfg.TokenManagement())
	cfg.SetDecorator(cfg.NewScaffold().Decorator())
	cfg.RootViewWithDecoration(".", func(wnd core.Window) core.View { return ui.Text("STARTSEITE") })

	users := std.Must(cfg.UserManagement()).UseCases
	usr := std.Must(users.Create(user.SU(), user.ShortRegistrationUser{Firstname: "Alice", Lastname: "Muster", Email: tokenUserMail, Password: tokenUserPwd, PasswordRepeated: tokenUserPwd, Verified: true}))
	if err := users.UpdateOtherPermissions(user.SU(), usr.ID, perms); err != nil {
		t.Fatal(err)
	}

	return tokens, usr.ID
}

func pollToken(t *testing.T, base string, secret token.Secret) (int, httptoken.PollResponse) {
	t.Helper()
	resp, err := http.Post(base+httptoken.PollPath, "application/json", strings.NewReader(`{"secret":"`+string(secret)+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var res httptoken.PollResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatal(err)
	}

	return resp.StatusCode, res
}

// A desktop application opens the page in a browser without a session: the user signs in, comes back to the page,
// allows the access, and the application gets the token by polling, once.
func TestAuthorizeClientInBrowser(t *testing.T) {
	var tokens application.TokenManagement
	var alice user.ID
	base := nagotest.Serve(t, func(cfg *application.Configurator) {
		tokens, alice = configureTokens(t, cfg, token.PermCreateUserToken)
	})

	secret := token.Secret(strings.Repeat("s3cret-", 7))
	if status, res := pollToken(t, base, secret); status != http.StatusAccepted || res.Status != httptoken.StatusPending {
		t.Fatalf("the application must wait: %d %+v", status, res)
	}

	values := core.Values{uitoken.ParamNonce: string(secret.Nonce()), uitoken.ParamName: "Meine App & Co"}
	browser := nagotest.Session(strings.Repeat("b", 64))
	win := nagotest.Dial(t, base, tokens.Pages.Authorize, nagotest.Values(values), browser)
	win.Find(nagotest.Text("„Meine App & Co“ möchte in Ihrem Namen auf Testanwendung zugreifen."))
	if n := win.FindAll(nagotest.Text("Zugriff erlauben")).Len(); n != 0 {
		t.Fatal("who has not signed in must not be able to allow the access")
	}

	win.Click(win.Find(nagotest.Text("Anmelden")))
	win.Type(win.Find(nagotest.ID("nago-login")), tokenUserMail)
	win.Type(win.Find(nagotest.ID("nago-password")), tokenUserPwd)
	win.Click(win.Find(nagotest.ID("nago-action-login")))

	if r := win.Route(); r.Path != tokens.Pages.Authorize {
		t.Fatalf("the sign-in must lead back to the page, got %+v", r)
	}

	win.Find(nagotest.Text("„Meine App & Co“ möchte in Ihrem Namen auf Testanwendung zugreifen."))
	win.Find(nagotest.TextContains("Alice Muster (" + tokenUserMail + ")"))
	picker := win.Find(nagotest.Type[*proto.DatePicker]()).Node().Component.(*proto.DatePicker)
	if want := token.DefaultAuthorizedUntil(); int(picker.Value.Day) != want.Day || int(picker.Value.Month) != int(want.Month) || int(picker.Value.Year) != want.Year {
		t.Errorf("expected %v as proposal, got %+v", want, picker.Value)
	}

	win.Click(win.Find(nagotest.Text("Zugriff erlauben")))
	win.Find(nagotest.Text("ZUGRIFF ERLAUBT"))

	status, res := pollToken(t, base, secret)
	if status != http.StatusOK || res.Status != httptoken.StatusApproved || res.ValidUntil != token.DefaultAuthorizedUntil().Format("2006-01-02") {
		t.Fatalf("the application must get the token: %d %+v", status, res)
	}
	if res.User == nil || res.User.Email != tokenUserMail {
		t.Errorf("the application must learn the account: %+v", res.User)
	}

	if s, err := tokens.UseCases.AuthenticateSubject(token.Plaintext(res.Token)); err != nil || s.ID() != alice {
		t.Fatalf("the token must authenticate as the user: %v", err)
	}

	if status, _ := pollToken(t, base, secret); status != http.StatusAccepted {
		t.Errorf("the token must be returned once, got %d", status)
	}

	// the user finds the token in their profile
	profile := nagotest.Dial(t, base, tokens.Pages.MyTokens, browser)
	profile.Find(nagotest.Text("Meine App & Co"))
	profile.Find(nagotest.Text(token.DefaultAuthorizedUntil().Format(xtime.GermanDate)))
}

// The user learns by mail, that a client has got a token, because the request may have come from someone else. An
// instance of an older version has no template for it and sends a plain mail.
func TestMailAfterClientAuthorized(t *testing.T) {
	for _, tt := range []struct {
		name        string
		old         bool
		contentType string
	}{
		{"template", false, "text/html"},
		{"instance of an older version", true, "text/plain"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var tokens application.TokenManagement
			var mails application.MailManagement
			var alice auth.Subject
			nagotest.Serve(t, func(cfg *application.Configurator) {
				var id user.ID
				tokens, id = configureTokens(t, cfg, token.PermCreateUserToken)
				mails = std.Must(cfg.MailManagement())
				alice = std.Must(std.Must(cfg.UserManagement()).UseCases.SubjectFromUser(user.SU(), id)).Unwrap()
				cfg.SetContextPath("https://app.example.com")
				if tt.old {
					if err := std.Must(cfg.TemplateManagement()).UseCases.DeleteProjectBlob(user.SU(), tplmail.ID, "clientauthorized.gohtml"); err != nil {
						t.Fatal(err)
					}
				}
			})

			secret := token.Secret(strings.Repeat("s3cret-", 7))
			if err := tokens.UseCases.ApproveNonce(alice, secret.Nonce(), token.ApprovalData{Name: "Meine App", ValidUntil: token.DefaultAuthorizedUntil()}); err != nil {
				t.Fatal(err)
			}

			res, err := tokens.UseCases.RedeemSecret(secret)
			if err != nil || res.Status != token.RedemptionApproved {
				t.Fatalf("premise: the client gets the token: %+v, %v", res, err)
			}

			// the event is delivered in the background
			var got []mail.Mail
			for deadline := time.Now().Add(10 * time.Second); len(got) == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
				for id, err := range mails.UseCases.FindOutgoingIDs(user.SU(), mail.OutgoingFilter{}) {
					if err != nil {
						t.Fatal(err)
					}
					got = append(got, std.Must(mails.UseCases.FindOutgoingByID(user.SU(), id)).Unwrap().Mail)
				}
			}

			if len(got) != 1 || len(got[0].To) != 1 || got[0].To[0].Address != tokenUserMail || len(got[0].Parts) != 1 {
				t.Fatalf("expected one mail to the user, got %+v", got)
			}
			if want := "Neuer Zugriff auf Dein Konto bei Testanwendung"; got[0].Subject != want {
				t.Errorf("expected subject %q, got %q", want, got[0].Subject)
			}

			part := got[0].Parts[0]
			if ct := part.Header.Get("Content-Type"); !strings.Contains(ct, tt.contentType) {
				t.Errorf("expected %s, got %s", tt.contentType, ct)
			}
			for _, want := range []string{"Meine App", token.DefaultAuthorizedUntil().Format(xtime.GermanDate), "https://app.example.com/" + string(tokens.Pages.MyTokens)} {
				if !strings.Contains(string(part.Encoded), want) {
					t.Errorf("expected %q in %s", want, part.Encoded)
				}
			}
			if strings.Contains(string(part.Encoded), string(res.Token)) {
				t.Error("the mail must not contain the token")
			}
		})
	}
}

// A single sign-on leads back to the page as well, with its parameters, but never to another site.
func TestReturnAfterSingleSignOn(t *testing.T) {
	nls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/nago/v1/exchange":
			_ = json.NewEncoder(w).Encode(map[string]string{"refresh": "refresh"})
		case "/api/nago/v1/refresh":
			_ = json.NewEncoder(w).Encode(map[string]any{"exp": 0, "user": map[string]string{"id": "a", "mail": tokenUserMail, "firstname": "Alice", "lastname": "Muster"}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(nls.Close)

	var tokens application.TokenManagement
	var sessions application.SessionManagement
	base := nagotest.Serve(t, func(cfg *application.Configurator) {
		tokens, _ = configureTokens(t, cfg, token.PermCreateUserToken)
		sessions = std.Must(cfg.SessionManagement())
		if err := std.Must(cfg.SettingsManagement()).UseCases.StoreGlobal(user.SU(), user.Settings{SSONLSServer: nls.URL}); err != nil {
			t.Fatal(err)
		}

		// an application may show the login on a page of its own
		users := std.Must(cfg.UserManagement())
		cfg.RootView("my/login", func(wnd core.Window) core.View {
			return uisession.Login(wnd, sessions.UseCases.Login, sessions.UseCases.StartNLSFlowTo, users.UseCases.SysUser, users.UseCases.FindByMail,
				cfg.SendPasswordResetMail, cfg.SendVerificationMail, std.Must(cfg.SettingsManagement()).UseCases.LoadGlobal, users.Pages.Register)
		})
	})

	nonce := string(token.Secret(strings.Repeat("s3cret-", 7)).Nonce())
	request := core.Values{uitoken.ParamNonce: nonce, uitoken.ParamName: "App & Co"}
	ownLogin := uisession.ReturnTo(tokens.Pages.Authorize, request)
	for k, v := range ownLogin {
		ownLogin[k] = url.QueryEscape(v) // like a navigation of the application
	}

	for i, tt := range []struct {
		name   string
		start  core.NavigationPath
		values core.Values
		want   core.NavigationPath
	}{
		{"page with parameters", tokens.Pages.Authorize, request, tokens.Pages.Authorize},
		{"login page of the application", "my/login", ownLogin, tokens.Pages.Authorize},
		{"without a page", sessions.Pages.Login, nil, "."},
		{"another site", sessions.Pages.Login, core.Values{"return": "https://evil.example/x"}, "."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			browser := nagotest.Session(strings.Repeat(fmt.Sprint(i), 64))
			login := nagotest.Dial(t, base, tt.start, nagotest.Values(tt.values), browser)
			if tt.start == tokens.Pages.Authorize {
				login.Click(login.Find(nagotest.Text("Anmelden")))
			}

			login.Click(login.Find(nagotest.Text("SSO")))
			links := login.Links()
			if len(links) != 1 || !strings.HasPrefix(links[0], nls.URL) {
				t.Fatalf("premise: the button opens the login service, got %v", links)
			}

			// the login service sends the browser back
			u, err := url.Parse(links[0])
			if err != nil {
				t.Fatal(err)
			}

			back := nagotest.Dial(t, base, sessions.Pages.Authentication, nagotest.Values(core.Values{"nonce": u.Query().Get("nonce")}), browser)
			// the exchange runs in the background, the window only follows its navigation by settling
			deadline := time.Now().Add(10 * time.Second)
			for back.Route().Path == sessions.Pages.Authentication && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			back.Settle()

			text := "STARTSEITE"
			if tt.want == tokens.Pages.Authorize {
				text = "„App & Co“ möchte in Ihrem Namen auf Testanwendung zugreifen."
			}

			back.WaitFor(nagotest.Text(text), 10*time.Second)
			if got := back.Route().Path; got != tt.want {
				t.Errorf("expected %s, got %s", tt.want, got)
			}
			if links := back.Links(); len(links) != 0 {
				t.Errorf("no other address may be opened, got %v", links)
			}
		})
	}
}

// The profile page leads to the tokens of the user, and the account view no longer does. Without the permission, the
// user neither sees the section nor the tokens nor may they allow anything to a client.
func TestTokensOfUserInProfile(t *testing.T) {
	const entry = "Access Tokens verwalten"
	secret := token.Secret(strings.Repeat("s3cret-", 7))

	for _, tt := range []struct {
		name  string
		perms []permission.ID
		want  int
	}{
		{"with permission", []permission.ID{token.PermCreateUserToken}, 1},
		{"without permission", nil, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var tokens application.TokenManagement
			var users user.UseCases
			var uid user.ID
			app := nagotest.New(t, func(cfg *application.Configurator) {
				tokens, uid = configureTokens(t, cfg, tt.perms...)
				users = std.Must(cfg.UserManagement()).UseCases
			})
			alice := std.Must(users.SubjectFromUser(user.SU(), uid)).Unwrap()

			win := app.Open(t, alice, "account/profile")
			if n := win.FindAll(nagotest.Text("Passwort ändern")).Len(); n != 1 {
				t.Fatalf("premise: the profile page is not there, %d entries for the password", n)
			}
			if n := win.FindAll(nagotest.ID(string(uitoken.SectionMyTokens))).Len(); n != tt.want {
				t.Errorf("expected %d sections, got %d", tt.want, n)
			}
			if n := win.FindAll(nagotest.Text(entry)).Len(); n != tt.want {
				t.Fatalf("expected %d entries, got %d", tt.want, n)
			}

			tokenPage := app.Open(t, alice, tokens.Pages.MyTokens)
			if n := tokenPage.FindAll(nagotest.Text("Meine Access Tokens")).Len(); n != tt.want {
				t.Errorf("page of the tokens shown = %d, expected %d", n, tt.want)
			}

			authorize := app.Open(t, alice, tokens.Pages.Authorize, nagotest.Values(core.Values{uitoken.ParamNonce: string(secret.Nonce())}))
			if n := authorize.FindAll(nagotest.Text("Zugriff erlauben")).Len(); n != tt.want {
				t.Errorf("button to allow the access shown = %d, expected %d", n, tt.want)
			}

			if tt.want == 0 {
				return
			}

			win.Click(win.Find(nagotest.Text(entry)))
			if r := win.Route(); r.Path != tokens.Pages.MyTokens {
				t.Errorf("the entry must lead to the tokens, got %s", r.Path)
			}

			authorize.Click(authorize.Find(nagotest.Text("Ablehnen")))
			authorize.Find(nagotest.Text("ZUGRIFF ABGELEHNT"))
			if res := std.Must(tokens.UseCases.RedeemSecret(secret)); res.Status != token.RedemptionDenied {
				t.Errorf("the client must learn the refusal, got %+v", res)
			}
		})
	}
}

// A request without a usable nonce offers nothing to allow, also not to a signed-in user.
func TestAuthorizeClientInvalidNonce(t *testing.T) {
	var tokens application.TokenManagement
	app := nagotest.New(t, func(cfg *application.Configurator) {
		tokens, _ = configureTokens(t, cfg)
	})

	for _, nonce := range []string{"", "abc", strings.Repeat("a", 42) + "/"} {
		win := app.Open(t, user.SU(), tokens.Pages.Authorize, nagotest.Values(core.Values{uitoken.ParamNonce: nonce}))
		win.Find(nagotest.Text(token.ErrInvalidNonce.Description()))
		if n := win.FindAll(nagotest.Text("Zugriff erlauben")).Len(); n != 0 {
			t.Errorf("nonce %q must not be allowed", nonce)
		}
	}
}
