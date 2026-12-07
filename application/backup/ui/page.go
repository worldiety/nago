// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uibackup

import (
	"fmt"
	"log/slog"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/backup"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/xstrings"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/cardlayout"
)

type Pages struct {
	BackupAndRestore core.NavigationPath
}

// restorePhase is the progress of a restore, which the page shows.
type restorePhase int

const (
	phaseIdle restorePhase = iota
	phaseUnpacking
	phaseStaged
	phaseRestarting
)

func BackupAndRestorePage(wnd core.Window, uc backup.UseCases) core.View {
	backupBtnEnabled := core.AutoState[bool](wnd).Init(func() bool {
		return true
	})

	return ui.VStack(
		ui.H1("Backup und Wiederherstellung"),
		cardlayout.Card("Backup").
			Body(ui.VStack(
				ui.Text("Mit dieser Funktion wird ein vollständiges Backup aller Daten erstellt. Das Backup enthält ggf. unverschlüsselte und im Klartext lesbare vertrauliche und personenbezogene Daten. "+
					"Die Backup-Datei muss entsprechend vertraulich und gemäß der Richtlinien behandelt werden. Dieser Vorgang wird entsprechend im Log mit Ihren Nutzerdaten hinterlegt. "+
					"Das System kann währenddessen weiter genutzt werden: die Datenbank wird zu einem einzigen Zeitpunkt gesichert, Dateien so, wie sie beim Kopieren vorliegen. "+
					"Der Download der Zip-Datei startet sofort. Warten Sie ab, bis der Download vollständig ist. "+
					"\n\n"+
					"Mit Nago verschlüsselte Stores bleiben verschlüsselt und können ohne den Masterkey nicht wieder hergestellt werden. Dieser Schlüssel ist nicht im Backup enthalten. Zu den standardmäßig verschlüsselten Stores gehören die Sessions und Secrets."),
			)).Footer(
			ui.PrimaryButton(func() {
				wnd.ExportFiles(core.ExportFilesOptions{
					Files: []core.File{backup.AsBackupFile(wnd.Context(), wnd.Subject(), uc.Backup)},
				})
				backupBtnEnabled.Set(false)
			}).Enabled(backupBtnEnabled.Get()).
				Title("Backup erstellen"),
		),

		restoreCard(wnd, uc),

		// export key
		ui.IfFunc(wnd.Subject().HasPermission(backup.PermExportMasterKey), func() core.View {
			presentKey := core.AutoState[bool](wnd)
			return cardlayout.Card("Hauptschlüssel exportieren").
				Body(ui.VStack(
					ui.IfFunc(presentKey.Get(), func() core.View {
						key, err := uc.ExportMasterKey(wnd.Subject())
						if err != nil {
							alert.ShowBannerError(wnd, err)
							return nil
						}

						return alert.Dialog("MasterKey", ui.PasswordField("MasterKey / Hauptschlüssel", key).FullWidth(), presentKey, alert.Ok())
					}),
					ui.Text("Mit dieser Funktion kann der NAGO Masterkey bzw. Hauptschlüssel exportiert werden. Dieser erlaubt die vollständige Wiederherstellung eines Backups mit NAGO verschlüsselten Stores, wie z.B. den Sessions oder Secrets."+
						"\n\n"+
						"Wird dieser Schlüssel veröffentlicht, sind alle Sessions und Secrets als kompromittiert anzusehen. Die Besitzer der Secrets müssen dann benachrichtigt werden und alle Secrets müssen gemäß Richtlinie rotiert werden."),
				)).Footer(
				ui.PrimaryButton(func() {
					presentKey.Set(true)
				}).Title("Masterkey auslesen"),
			)
		}),

		// import key
		ui.IfFunc(wnd.Subject().HasPermission(backup.PermReplaceMasterKey), func() core.View {
			presentKey := core.AutoState[bool](wnd)
			keyState := core.AutoState[string](wnd)

			return cardlayout.Card("Hauptschlüssel ersetzen").
				Body(ui.VStack(
					ui.IfFunc(presentKey.Get(), func() core.View {

						return alert.Dialog(
							"MasterKey",
							ui.Form(
								ui.PasswordField("Neuer Masterkey", keyState.Get()).ID("masterkey-restore").AutoComplete(false).InputValue(keyState).FullWidth(),
							).Autocomplete(false),
							presentKey,
							alert.Cancel(nil),
							alert.Save(func() (close bool) {
								if err := uc.ReplaceMasterKey(wnd.Subject(), keyState.Get()); err != nil {
									alert.ShowBannerError(wnd, err)
									return false
								}

								return true
							}),
						)
					}),
					ui.Text("Mit dieser Funktion kann der NAGO Masterkey bzw. Hauptschlüssel durch einen anderen ersetzt werden. "+
						"Dieser erlaubt die vollständige Wiederherstellung eines Backups mit NAGO verschlüsselten Stores, wie z.B. den Sessions oder Secrets. "+
						"Das funktioniert nur, sofern der Schlüssel nicht über die Hostingumgebung verwaltet wird. "+
						"\n\n"+
						"Damit der neue Masterkey angewendet wird, muss dieser Service neugestartet werden."),
				)).Footer(
				ui.PrimaryButton(func() {
					presentKey.Set(true)
				}).Title("Masterkey ersetzen"),
			)
		}),
	).Alignment(ui.Leading).Gap(ui.L16).FullWidth()
}

// restoreCard uploads a backup, which the server unpacks beside the data, shows what it holds and lets the next start
// replace the data by it.
func restoreCard(wnd core.Window, uc backup.UseCases) core.View {
	staged := core.AutoState[option.Opt[backup.Staged]](wnd).Init(func() option.Opt[backup.Staged] {
		opt, err := uc.FindStaged(wnd.Subject())
		if err != nil {
			slog.Error("cannot find the unpacked backup", "err", err)
			return option.None[backup.Staged]()
		}

		return opt
	})

	phase := core.AutoState[restorePhase](wnd).Init(func() restorePhase {
		if staged.Get().IsSome() {
			return phaseStaged
		}

		return phaseIdle
	})

	confirmPresented := core.AutoState[bool](wnd)

	const intro = "Mit dieser Funktion wird ein Zustand aus einem Backup wiederhergestellt. Alle vorhandenen Daten werden dabei durch das Backup ersetzt. " +
		"Versichern Sie sich, dass die Backup-Datei aus einer vertraulichen Quelle stammt, da ansonsten Dritte Zugriff auf das System erlangen können. " +
		"Dieser Vorgang wird entsprechend im Log mit Ihren Nutzerdaten hinterlegt. " +
		"\n\n" +
		"Das hochgeladene Backup wird zunächst nur geprüft und neben den Daten entpackt. Erst nach Ihrer Bestätigung startet die Anwendung neu und ersetzt dabei die Daten. " +
		"Backups früherer Versionen mit einer index.json können nicht mehr eingespielt werden. " +
		"\n\n" +
		"Mit Nago verschlüsselte Stores bleiben verschlüsselt und können ohne den Masterkey nicht wieder hergestellt werden. Dieser Schlüssel ist nicht im Backup enthalten. Zu den standardmäßig verschlüsselten Stores gehören die Sessions und Secrets."

	card := cardlayout.Card("Wiederherstellung").Frame(ui.Frame{}.FullWidth())
	switch phase.Get() {
	case phaseUnpacking:
		return card.Body(ui.Text("Das Backup wird geprüft und entpackt. Das kann bei großen Datenmengen einige Minuten dauern. Lassen Sie diese Seite geöffnet."))

	case phaseRestarting:
		return card.Body(ui.Text("Die Wiederherstellung ist bestätigt. Die Anwendung startet neu und ersetzt dabei die Daten. " +
			"Laden Sie die Seite in einigen Augenblicken neu. Gegebenenfalls müssen Sie sich erneut anmelden."))

	case phaseStaged:
		if staged.Get().IsNone() {
			break
		}

		s := staged.Get().Unwrap()
		return card.Body(ui.VStack(
			ui.Text("Das folgende Backup ist geprüft und entpackt. Die vorhandenen Daten sind noch unverändert."),
			stagedDetails(wnd, s),
			alert.Dialog("Daten ersetzen?", ui.Text("Alle Daten der Anwendung werden durch das Backup vom "+s.Manifest.CreatedAt.Local().Format("02.01.2006 15:04")+" ersetzt. "+
				"Die Anwendung startet dafür neu und ist kurz nicht erreichbar. Die bisherigen Daten werden nach dem Start gelöscht. "+
				"Dieser Vorgang kann nicht rückgängig gemacht werden."), confirmPresented, alert.Cancel(nil), alert.Confirm(func() (close bool) {
				if err := uc.ApplyRestore(wnd.Subject()); err != nil {
					alert.ShowBannerError(wnd, err)
					return true
				}

				phase.Set(phaseRestarting)
				return true
			})),
		).Alignment(ui.Leading).Gap(ui.L16).FullWidth()).Footer(ui.HStack(
			ui.SecondaryButton(func() {
				if err := uc.DiscardRestore(wnd.Subject()); err != nil {
					alert.ShowBannerError(wnd, err)
					return
				}

				staged.Set(option.None[backup.Staged]())
				phase.Set(phaseIdle)
			}).Title("Verwerfen"),
			ui.PrimaryButton(func() {
				confirmPresented.Set(true)
			}).Title("Wiederherstellen"),
		).Gap(ui.L8))
	}

	return card.Body(ui.Text(intro)).Footer(
		ui.PrimaryButton(func() {
			wnd.ImportFiles(core.ImportFilesOptions{
				Multiple:         false,
				MaxBytes:         1024 * 1024 * 1024 * 1024, // 1TiB limit
				AllowedMimeTypes: []string{"application/zip"},
				OnCompletion: func(files []core.File) {
					if len(files) != 1 {
						alert.ShowBannerError(wnd, std.NewLocalizedError("Fehlerhafter Upload", "Exakt eine Datei erwartet."))
						return
					}

					reader, err := files[0].Open()
					if err != nil {
						alert.ShowBannerError(wnd, err)
						return
					}

					defer reader.Close()

					phase.Set(phaseUnpacking)
					s, err := uc.Restore(wnd.Context(), wnd.Subject(), reader)
					if err != nil {
						phase.Set(phaseIdle)
						alert.ShowBannerError(wnd, err)
						return
					}

					staged.Set(option.Some(s))
					phase.Set(phaseStaged)
				},
			})
		}).Title("Backup hochladen"),
	)
}

// stagedDetails shows what an unpacked backup holds.
func stagedDetails(wnd core.Window, s backup.Staged) core.View {
	row := func(label, value string) core.View {
		return ui.HStack(
			ui.Text(label).Font(ui.TitleSmall).Frame(ui.Frame{MinWidth: ui.L160}),
			ui.Text(value),
		).Alignment(ui.Leading).Gap(ui.L8)
	}

	return ui.VStack(
		row("Erstellt am", s.Manifest.CreatedAt.Local().Format("02.01.2006 15:04:05")),
		row("Anwendung", s.Manifest.Application),
		ui.If(s.OtherApplication, alert.Banner("Andere Anwendung", "Das Backup stammt von einer anderen Anwendung. Prüfen Sie, ob Sie es wirklich einspielen wollen.")),
		row("Umfang", fmt.Sprintf("%d Dateien, %s", s.Manifest.Files, xstrings.FormatByteSize(wnd.Locale(), s.Manifest.Bytes, 1))),
	).Alignment(ui.Leading).Gap(ui.L8)
}
