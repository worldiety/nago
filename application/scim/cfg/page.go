// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgscim

import (
	"fmt"
	"slices"
	"strings"

	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/scim"
	"go.wdy.de/nago/application/settings"
	"go.wdy.de/nago/application/token"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/presentation/core"
	heroOutline "go.wdy.de/nago/presentation/icons/hero/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/form"
)

const dateFormat = "02.01.2006"

type pageDeps struct {
	management  Management
	tenantURL   string
	createToken token.Create
	loadGlobal  settings.LoadGlobal
	storeGlobal settings.StoreGlobal
	findAll     user.FindAll
}

// page lets the administrators connect a directory, change the settings and follow the status.
func page(wnd core.Window, deps pageDeps) core.View {
	if err := wnd.Subject().Audit(PermManage); err != nil {
		return alert.BannerError(err)
	}

	stateSettings := core.AutoState[scim.Settings](wnd).Init(func() scim.Settings {
		return settings.ReadGlobal[scim.Settings](deps.loadGlobal)
	})

	tokenPresented := core.AutoState[bool](wnd)
	plaintext := core.AutoState[string](wnd)
	tokenCopied := core.AutoState[bool](wnd)

	return ui.VStack(
		ui.H1("Verzeichnisabgleich (SCIM)"),
		ui.Text("Ein Verzeichnisdienst wie Microsoft Entra ID legt über SCIM Konten und Gruppen an, hält sie aktuell und sperrt sie, sobald jemand dort keinen Zugriff mehr hat. Anmelden tun sich die Personen weiterhin über den SSO-Login oder ihr Passwort."),
		tokenDialog(wnd, tokenPresented, plaintext, tokenCopied),
		form.Card(
			ui.H2("Einrichtung"),
			ui.TextField("Tenant-URL", deps.tenantURL).Disabled(true).FullWidth(),
			ui.Text("So verbinden Sie Microsoft Entra ID:"),
			ui.Text("1. In Entra unter Unternehmensanwendungen eine eigene Anwendung (nicht aus dem Katalog) anlegen und unter Bereitstellung den Modus „Automatisch“ wählen."),
			ui.Text("2. Die Tenant-URL von oben eintragen, empfohlen mit dem Zusatz ?aadOptscim062020, und als geheimes Token ein Token von hier erzeugen."),
			ui.Text("3. Im Mapping für Benutzer externalId auf objectId setzen und unten „Externe ID ist die Entra-Objekt-ID“ einschalten."),
			ui.Text("4. Mit „Bei Bedarf bereitstellen“ einzelne Personen testen, dann die Bereitstellung starten."),
			ui.HStack(
				ui.PrimaryButton(func() {
					_, secret, err := deps.createToken(wnd.Subject(), token.CreationData{
						Name:        "SCIM",
						Description: "Token für den Verzeichnisabgleich per SCIM",
						Permissions: []permission.ID{scim.PermProvision},
					})
					if err != nil {
						alert.ShowBannerError(wnd, err)
						return
					}

					plaintext.Set(string(secret))
					tokenCopied.Set(false)
					tokenPresented.Set(true)
				}).Title("Token erzeugen"),
			).FullWidth().Alignment(ui.Trailing),
		).Gap(ui.L8),
		form.Card(
			ui.H2("Einstellungen"),
			form.Auto[scim.Settings](form.AutoOptions{}, stateSettings),
			ui.Text("Ob der SSO-Login neue Konten anlegt oder nur bestehende anmeldet, steht in den Einstellungen der Nutzerverwaltung unter „Nur bestehende Konten“."),
			ui.HStack(
				ui.PrimaryButton(func() {
					if err := deps.storeGlobal(wnd.Subject(), stateSettings.Get()); err != nil {
						alert.ShowBannerError(wnd, err)
						return
					}

					alert.ShowBannerMessage(wnd, alert.Message{Title: "Gespeichert", Message: "Die Einstellungen gelten ab sofort."})
				}).Title("Speichern"),
			).FullWidth().Alignment(ui.Trailing),
		).Gap(ui.L8),
		statusCard(wnd, deps),
	).Alignment(ui.Leading).
		Gap(ui.L16).
		Frame(ui.Frame{}.Larger())
}

func tokenDialog(wnd core.Window, presented *core.State[bool], plaintext *core.State[string], copied *core.State[bool]) core.View {
	if !presented.Get() {
		return nil
	}

	copyIcon, copyTitle := heroOutline.ClipboardDocument, "Kopieren"
	if copied.Get() {
		copyIcon, copyTitle = heroOutline.ClipboardDocumentCheck, "Kopiert"
	}

	return alert.Dialog(
		"Token für den Verzeichnisdienst",
		ui.VStack(
			ui.Text("Dieses Token wird nur jetzt angezeigt. Tragen Sie es in Entra als geheimes Token ein. Verwalten und widerrufen lässt es sich unter Access Tokens."),
			ui.Text("Behandeln Sie das Token wie ein Administratorpasswort: Wer es besitzt, kann bestehende Konten über ihre E-Mail-Adresse übernehmen."),
			ui.TextField("Geheimes Token", plaintext.Get()).Disabled(true).FullWidth(),
			ui.HStack(
				ui.SecondaryButton(func() {
					if err := wnd.Clipboard().SetText(plaintext.Get()); err != nil {
						alert.ShowBannerError(wnd, err)
						return
					}

					copied.Set(true)
				}).PreIcon(copyIcon).Title(copyTitle),
			).FullWidth().Alignment(ui.Trailing),
		).Alignment(ui.Leading).Gap(ui.L8),
		presented,
		alert.Closeable(),
	)
}

func statusCard(wnd core.Window, deps pageDeps) core.View {
	uc := deps.management.UseCases

	lastRequest := "noch keine"
	if t := uc.Status.LastRequest(); !t.IsZero() {
		lastRequest = t.Local().Format("02.01.2006 15:04:05")
	}

	nUsers, nGroups, err := uc.Counts(user.SU())
	if err != nil {
		return alert.BannerError(err)
	}

	views := []core.View{
		ui.H2("Status"),
		ui.Text(fmt.Sprintf("Letzte Anfrage seit dem Start: %s", lastRequest)),
		ui.Text(fmt.Sprintf("Bereitgestellte Konten: %d, bereitgestellte Gruppen: %d", nUsers, nGroups)),
	}

	if conflicts := uc.Status.Conflicts(); len(conflicts) > 0 {
		views = append(views, ui.H2("Nicht verknüpfte Personen"))
		for _, c := range conflicts {
			views = append(views, ui.Text(fmt.Sprintf("%s (%s): %s", c.UserName, c.Email, c.Detail)))
		}
	}

	var marked []user.User
	for usr, err := range deps.findAll(user.SU()) {
		if err != nil {
			return alert.BannerError(err)
		}

		if !usr.DeleteAt.IsZero() {
			marked = append(marked, usr)
		}
	}

	if len(marked) > 0 {
		slices.SortFunc(marked, func(a, b user.User) int { return a.DeleteAt.Compare(b.DeleteAt) })
		views = append(views, ui.H2("Zur Löschung vorgemerkt"))
		for _, usr := range marked {
			views = append(views, ui.Text(fmt.Sprintf("%s: Löschen am %s", strings.TrimSpace(usr.String()), usr.DeleteAt.Local().Format(dateFormat))))
		}
	}

	if failures := uc.Status.Failures(); len(failures) > 0 {
		views = append(views, ui.H2("Letzte Fehler"))
		for _, f := range failures {
			views = append(views, ui.Text(fmt.Sprintf("%s %s %s: %d %s", f.At.Local().Format("02.01.2006 15:04:05"), f.Method, f.Path, f.Status, f.Detail)))
		}
	}

	return form.Card(views...).Gap(ui.L8)
}
