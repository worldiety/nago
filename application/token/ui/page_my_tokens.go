// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uitoken

import (
	"go.wdy.de/nago/application/token"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/xtime"
	"go.wdy.de/nago/presentation/core"
	flowbiteOutline "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/form"
)

// PageMyTokens is the page of the tokens of the signed-in user: list, create, rotate and delete them, also those,
// which the user allowed a client on [PageAuthorize]. It requires [token.PermCreateUserToken]. Such a token acts as
// the user with their current permissions, see [token.CreateUserToken]. A button opens the OpenAPI documentation, if
// opts names it.
func PageMyTokens(wnd core.Window, uc token.UseCases, opts PageCrudOptions) core.View {
	if !wnd.Subject().Valid() {
		return alert.BannerError(user.InvalidSubjectErr)
	}

	if err := wnd.Subject().Audit(token.PermCreateUserToken); err != nil {
		return alert.BannerError(err)
	}

	selectedToken := core.AutoState[token.Token](wnd)
	rotatePresented := core.AutoState[bool](wnd)
	deletePresented := core.AutoState[bool](wnd)
	createPresented := core.AutoState[bool](wnd)

	plainTokenPresented := core.AutoState[bool](wnd)
	plainToken := core.AutoState[string](wnd).Observe(func(newValue string) {
		plainTokenPresented.Set(newValue != "")
	})

	var rows []ui.TTableRow
	for tok, err := range uc.FindUserTokens(wnd.Subject()) {
		if err != nil {
			return alert.BannerError(err)
		}

		rows = append(rows, ui.TableRow(
			ui.TableCell(ui.Text(tok.Name)),
			ui.TableCell(ui.Text(tok.Description)),
			ui.TableCell(ui.Text(tok.CreatedAt.Format(xtime.GermanDate))),
			ui.TableCell(ui.Text(formatValidUntil(tok.ValidUntil))),
			ui.TableCell(ui.HStack(
				ui.SecondaryButton(func() {
					selectedToken.Set(tok)
					deletePresented.Set(true)
				}).PreIcon(flowbiteOutline.TrashBin).AccessibilityLabel(tok.Name+" löschen"),

				ui.SecondaryButton(func() {
					selectedToken.Set(tok)
					rotatePresented.Set(true)
				}).PreIcon(flowbiteOutline.Refresh).AccessibilityLabel(tok.Name+" rotieren"),
			).Gap(ui.L8)).Alignment(ui.Trailing),
		))
	}

	return ui.VStack(
		ui.H1("Meine Access Tokens"),
		ui.TextLayout(
			ui.Text("Mit einem eigenen Access Token greifen Anwendungen, Skripte und Werkzeuge in Ihrem Namen auf die Programmierschnittstelle (REST-API) dieser Anwendung zu. Der Token hat genau Ihre Berechtigungen, auch wenn diese sich später ändern. Geben Sie ihn nicht weiter und löschen Sie ihn, wenn Sie ihn nicht mehr brauchen."),
		),
		createUserTokenDialog(wnd, createPresented, plainToken, uc),
		deleteDialog(wnd, deletePresented, selectedToken.Get(), uc),
		rotateDialog(wnd, rotatePresented, selectedToken.Get(), plainToken, uc),
		PlainTokenDialog(wnd, plainTokenPresented, plainToken),
		ui.HStack(
			ui.If(opts.APIDoc != "", ui.SecondaryButton(func() {
				core.HTTPOpen(wnd.Navigation(), opts.APIDoc, "_blank")
			}).PreIcon(flowbiteOutline.BookOpen).AccessibilityLabel("Open API Dokumentation anzeigen")),
			ui.PrimaryButton(func() {
				createPresented.Set(true)
			}).Title("Access Token erstellen"),
		).FullWidth().Alignment(ui.Trailing).Gap(ui.L8),
		ui.Table(
			ui.TableColumn(ui.Text("Name")),
			ui.TableColumn(ui.Text("Beschreibung")),
			ui.TableColumn(ui.Text("Erstellt am")),
			ui.TableColumn(ui.Text("Läuft ab am")),
			ui.TableColumn(ui.Text("Optionen")),
		).Rows(rows...),
		ui.If(len(rows) == 0, ui.Text("Sie haben noch keine Access Tokens.")),
	).Alignment(ui.Leading).FullWidth().Gap(ui.L16)
}

func createUserTokenDialog(wnd core.Window, presented *core.State[bool], plainToken *core.State[string], uc token.UseCases) core.View {
	if !presented.Get() {
		return nil
	}

	tokenState := core.AutoState[token.UserCreationData](wnd)

	return alert.Dialog(
		"Eigenen Access Token erstellen",
		form.Auto(form.AutoOptions{Window: wnd}, tokenState),
		presented,
		alert.Width(ui.L560),
		alert.Cancel(nil),
		alert.Save(func() (close bool) {
			_, plain, err := uc.CreateUserToken(wnd.Subject(), tokenState.Get())
			if err != nil {
				alert.ShowBannerError(wnd, err)
				return false
			}

			tokenState.Set(token.UserCreationData{})
			plainToken.Set(string(plain))
			plainToken.Notify()

			return true
		}),
	)
}
