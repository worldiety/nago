// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uitoken

import (
	"fmt"
	"time"

	uisession "go.wdy.de/nago/application/session/ui"
	"go.wdy.de/nago/application/theme"
	"go.wdy.de/nago/application/token"
	"go.wdy.de/nago/application/xerror"
	"go.wdy.de/nago/pkg/xtime"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
)

// The parameters of [PageAuthorize], which a client puts into the address.
const (
	// ParamNonce is the [token.Nonce] of the client.
	ParamNonce = "nonce"
	// ParamName is the name of the client, which is shown to the user and becomes the name of the token. It is
	// optional.
	ParamName = "name"
)

// authorizeOutcome is the state of a [PageAuthorize].
type authorizeOutcome int

const (
	authorizeOpen authorizeOutcome = iota
	authorizeApproved
	authorizeDenied
	authorizeExpired
)

// PageAuthorize asks the signed-in user, whether a client, e.g. a desktop application, may act on their behalf, see
// [token.ApproveNonce]. The client opens the page in the browser with [ParamNonce] and [ParamName]. The user picks
// the day, on which the access ends, and allows or denies it. Who has not signed in does so first and comes back.
func PageAuthorize(wnd core.Window, uc token.UseCases) core.View {
	nonce := token.Nonce(wnd.Values()[ParamNonce])
	request := fmt.Sprintf("„%s“ möchte in Ihrem Namen auf %s zugreifen.", token.ClientName(wnd.Values()[ParamName]), wnd.Application().Name())
	if !nonce.Valid() {
		// not an alert.BannerError: it is no failure of the application and needs no code for the support
		p := xerror.PresentOrGeneric(wnd, token.ErrInvalidNonce)
		return authorizeFrame(wnd, request, alert.Banner(p.Title, p.Message).Frame(ui.Frame{}.FullWidth()))
	}

	if !wnd.Subject().Valid() {
		return authorizeFrame(wnd, request,
			ui.Text("Melden Sie sich an, um darüber zu entscheiden."),
			ui.PrimaryButton(func() {
				pages, ok := core.FromContext[uisession.Pages](wnd.Context(), "")
				if !ok {
					alert.ShowBannerError(wnd, fmt.Errorf("the application has no session management and thus no login page"))
					return
				}

				wnd.Navigation().ForwardTo(pages.Login, uisession.ReturnTo(wnd.Path(), wnd.Values()))
			}).Title("Anmelden"),
		)
	}

	if err := wnd.Subject().Audit(token.PermCreateUserToken); err != nil {
		return authorizeFrame(wnd, request, alert.BannerError(err))
	}

	// A client gives up after token.AuthorizationLifetime. The page does not know, since when it waits, but at least as
	// long as the page is open. This only spares the user an approval, which nobody redeems, and is no rule: an answer,
	// which is too late, expires on its own.
	openedAt := core.AutoState[time.Time](wnd).Init(time.Now)
	validUntil := core.AutoState[xtime.Date](wnd).Init(token.DefaultAuthorizedUntil)
	outcome := core.AutoState[authorizeOutcome](wnd)

	switch outcome.Get() {
	case authorizeApproved:
		return authorizeFrame(wnd, request, alert.Banner("Zugriff erlaubt", "Kehren Sie zur Anwendung zurück. Sie können dieses Fenster schließen.").Intent(alert.IntentSuccess).Frame(ui.Frame{}.FullWidth()))
	case authorizeDenied:
		return authorizeFrame(wnd, request, alert.Banner("Zugriff abgelehnt", "Die Anwendung erhält keinen Zugriff. Sie können dieses Fenster schließen.").Intent(alert.IntentOk).Frame(ui.Frame{}.FullWidth()))
	case authorizeExpired:
		return authorizeFrame(wnd, request, alert.Banner("Anfrage abgelaufen", "Die Anwendung wartet nicht mehr auf Ihre Antwort. Starten Sie den Vorgang in der Anwendung erneut.").Frame(ui.Frame{}.FullWidth()))
	}

	answer := func(fn func() error, then authorizeOutcome) func() {
		return func() {
			if time.Since(openedAt.Get()) > token.AuthorizationLifetime {
				outcome.Set(authorizeExpired)
				return
			}

			if err := fn(); err != nil {
				alert.ShowBannerError(wnd, err)
				return
			}

			outcome.Set(then)
		}
	}

	var dateErr string
	if err := token.CheckAuthorizedUntil(validUntil.Get()); err != nil {
		dateErr = xerror.PresentOrGeneric(wnd, err).Message
	}

	content := ui.VStack(
		ui.Text(fmt.Sprintf("Sie sind als %s angemeldet. Die Anwendung erhält einen Access Token mit genau Ihren Berechtigungen, auch wenn diese sich später ändern. Sie können ihn jederzeit über „Mein Profil“ löschen.", userName(wnd))),
		// security note: anyone can send a user a link to this page, thus the user must know, that the request is
		// their own. The name proves nothing.
		alert.Banner("Haben Sie das selbst gestartet?", "Erlauben Sie den Zugriff nur, wenn Sie den Vorgang gerade selbst in der Anwendung gestartet haben. Lehnen Sie ab, wenn Sie über einen Link hierher gekommen sind. Der Name der Anwendung ist nicht überprüft.").
			Intent(alert.IntentWarning).
			Frame(ui.Frame{}.FullWidth()),
		ui.SingleDatePicker("Läuft ab am", validUntil.Get(), validUntil).
			SupportingText(fmt.Sprintf("Ab diesem Tag hat die Anwendung keinen Zugriff mehr. Spätestens am %s.", token.MaxAuthorizedUntil().Format(xtime.GermanDate))).
			ErrorText(dateErr).
			Frame(ui.Frame{}.FullWidth()),
	).Alignment(ui.Leading).Gap(ui.L16).FullWidth().NoClip(true)

	return authorizeFrame(wnd, request, content,
		ui.SecondaryButton(answer(func() error {
			return uc.DenyNonce(wnd.Subject(), nonce)
		}, authorizeDenied)).Title("Ablehnen"),
		ui.PrimaryButton(answer(func() error {
			return uc.ApproveNonce(wnd.Subject(), nonce, token.ApprovalData{
				Name:       wnd.Values()[ParamName],
				ValidUntil: validUntil.Get(),
			})
		}, authorizeApproved)).Title("Zugriff erlauben").Enabled(dateErr == ""),
	)
}

// authorizeFrame shows the content in the card of the login page without the scaffold of the application: the user
// shall decide and not navigate away, e.g. by the login of the scaffold, which does not lead back.
func authorizeFrame(wnd core.Window, request string, content core.View, actions ...core.View) core.View {
	cfg := core.GlobalSettings[theme.Settings](wnd)

	return ui.VStack(
		ui.WindowTitle("Anwendung verbinden"),
		alert.BannerMessages(wnd),
		uisession.LoginRegisterCardWithWidth(wnd, ui.L560, cfg.PageLogoLight, cfg.PageLogoDark, cfg.PageLogoAltText, "Anwendung verbinden", request, content, actions...),
	).Frame(ui.Frame{}.MatchScreen())
}

// userName names the account of the window, so that the user notices a wrong one.
func userName(wnd core.Window) string {
	name, mail := wnd.Subject().Name(), wnd.Subject().Email()
	switch {
	case name == "":
		return mail
	case mail == "" || mail == name:
		return name
	default:
		return fmt.Sprintf("%s (%s)", name, mail)
	}
}
