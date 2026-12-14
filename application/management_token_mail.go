// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"fmt"

	"go.wdy.de/nago/application/token"
	"go.wdy.de/nago/application/user/tplmail"
	"go.wdy.de/nago/pkg/xtime"
	"go.wdy.de/nago/presentation/core"
)

// sendClientAuthorized tells the user by mail, that a client has got a token of them. An application without the mail
// management sends nothing.
//
// security note: the user may have followed the link of someone else, see [token.ApproveNonce]. The mail cannot prevent
// it, but shows it afterwards and leads to the page, on which the user deletes the token.
func (c *Configurator) sendClientAuthorized(evt token.ClientAuthorized) error {
	if !c.HasMailManagement() {
		return nil
	}

	optUsr, err := c.userManagement.UseCases.FindByID(c.SysUser(), evt.User)
	if err != nil {
		return fmt.Errorf("cannot find user: %w", err)
	}

	if optUsr.IsNone() {
		// deleted meanwhile and the token as well
		return nil
	}

	usr := optUsr.Unwrap()
	model := tplmail.ClientAuthorizedModel{
		ID:              usr.ID,
		Firstname:       usr.Contact.Firstname,
		Lastname:        usr.Contact.Lastname,
		Email:           usr.Email,
		ClientName:      evt.Name,
		ValidUntil:      evt.ValidUntil.Format(xtime.GermanDate),
		TokensURL:       core.URI(c.ContextPathURI(string(c.tokenManagement.Pages.MyTokens), nil)),
		ApplicationName: c.applicationName,
	}

	return c.sendMailTemplateOrText(usr.Email, tplmail.ClientAuthorizedSubject, tplmail.ClientAuthorized, model,
		fmt.Sprintf("Neuer Zugriff auf Dein Konto bei %s", model.ApplicationName),
		fmt.Sprintf("Mit Deinem Konto bei %s wurde im Browser einer Anwendung der Zugriff erlaubt. Sie hat jetzt ein eigenes Access Token und kann damit alles, was Du auch kannst.\n\nName der Anwendung laut eigener Angabe: %s\nDer Zugriff endet am: %s\n\nWarst Du das selbst, musst Du nichts tun. Falls nicht, oder falls Dir jemand den Link dazu geschickt hat, lösche das Token sofort und informiere Deine Administration:\n\n%s",
			model.ApplicationName, model.ClientName, model.ValidUntil, model.TokensURL),
	)
}
