// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uiuser

import (
	"time"

	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/xtime"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
)

// viewDeletionMark shows the date, at which the account is deleted, see [user.User.DeleteAt], and offers to change
// or to remove the mark. Both are applied immediately. Without a mark, nothing is shown.
func viewDeletionMark(wnd core.Window, ucUsers user.UseCases, usr *core.State[UserModel]) core.View {
	changePresented := core.AutoState[bool](wnd)

	at := usr.Get().DeleteAt
	if at.IsZero() {
		return nil
	}

	canChange := wnd.Subject().HasPermission(user.PermDelete)

	return ui.VStack(
		ui.IfFunc(changePresented.Get(), func() core.View {
			return dlgChangeDeletionDate(wnd, ucUsers, usr, changePresented)
		}),
		ui.HStack(
			ui.ImageIcon(icons.TrashBin),
			ui.VStack(
				ui.Text(deletionStr(wnd, at)).Font(ui.SubTitle),
				ui.Text("Das Konto ist zur Löschung vorgemerkt und wird an diesem Tag automatisch gelöscht. Änderungen werden sofort übernommen."),
			).Alignment(ui.Leading).Gap(ui.L4),
			ui.Spacer(),
			ui.SecondaryButton(func() {
				changePresented.Set(true)
			}).PreIcon(icons.CalendarEdit).Title("Datum ändern").Enabled(canChange),
			ui.SecondaryButton(func() {
				if err := ucUsers.ScheduleDeletion(wnd.Subject(), usr.Get().ID, time.Time{}); err != nil {
					alert.ShowBannerError(wnd, err)
					return
				}

				u := usr.Get()
				u.DeleteAt = time.Time{}
				usr.Set(u)
				usr.Notify()
			}).Title("Löschung aufheben").Enabled(canChange),
		).FullWidth().Gap(ui.L8),
	).FullWidth().
		Border(ui.Border{}.Radius(ui.L16).Width(ui.L1).Color(ui.ColorInputBorder)).
		Padding(ui.Padding{}.All(ui.L16))
}

// dlgChangeDeletionDate asks for the day, at which the account is deleted.
func dlgChangeDeletionDate(wnd core.Window, ucUsers user.UseCases, usr *core.State[UserModel], presented *core.State[bool]) core.View {
	loc := wnd.Location()
	date := core.AutoState[xtime.Date](wnd).Init(func() xtime.Date {
		at := usr.Get().DeleteAt.In(loc)
		return xtime.Date{Day: at.Day(), Month: at.Month(), Year: at.Year()}
	})

	errText := core.AutoState[string](wnd)

	return alert.Dialog(
		"Löschdatum ändern",
		ui.VStack(
			ui.Text("Das Konto wird zu Beginn des gewählten Tages automatisch gelöscht."),
			ui.SingleDatePicker("Löschen am", date.Get(), date).
				ErrorText(errText.Get()).
				Frame(ui.Frame{}.FullWidth()),
		).FullWidth().Alignment(ui.Leading).Gap(ui.L16),
		presented,
		alert.Closeable(),
		alert.Cancel(nil),
		alert.Save(func() (close bool) {
			if date.Get().IsZero() {
				errText.Set("Bitte wählen Sie ein Datum.")
				return false
			}

			now := time.Now().In(loc)
			today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
			at := date.Get().Time(loc)
			if at.Before(today) {
				errText.Set("Das Datum darf nicht in der Vergangenheit liegen.")
				return false
			}

			if err := ucUsers.ScheduleDeletion(wnd.Subject(), usr.Get().ID, at); err != nil {
				alert.ShowBannerError(wnd, err)
				return false
			}

			errText.Set("")
			u := usr.Get()
			u.DeleteAt = at
			usr.Set(u)
			usr.Notify()

			return true
		}),
	)
}
