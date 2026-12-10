// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uiuser

import (
	"errors"
	"os"
	"strings"

	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/consent"
	"go.wdy.de/nago/application/image"
	httpimage "go.wdy.de/nago/application/image/http"
	"go.wdy.de/nago/application/localization/rstring"
	"go.wdy.de/nago/application/role"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/xstrings"
	"go.wdy.de/nago/presentation/core"
	flowbiteSolid "go.wdy.de/nago/presentation/icons/flowbite/solid"
	heroSolid "go.wdy.de/nago/presentation/icons/hero/solid"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/avatar"
	"go.wdy.de/nago/presentation/ui/cardlayout"
	"go.wdy.de/nago/presentation/ui/list"
	"golang.org/x/text/language"
)

var (
	StrSSOUserCannotEditProfile = i18n.MustString("nago.iam.user.profile.cannot_edit_sso", i18n.Values{language.English: "User is managed by external Single Sign On System and profile data cannot be edited.", language.German: "Der Benutzer wird durch ein externes Single-Sign-On-System verwaltet, und die Profildaten können nicht bearbeitet werden."})
)

func ProfilePage(
	wnd core.Window,
	pages Pages,
	changeMyPassword user.ChangeMyPassword,
	readMyContact user.ReadMyContact,
	findMyRoles role.FindMyRoles,
	findUserByID user.FindByID,
	consent user.Consent,
) core.View {
	if !wnd.Subject().Valid() {
		return alert.BannerError(user.PermissionDeniedErr)
	}

	optUsr, err := findUserByID(wnd.Subject(), wnd.Subject().ID())
	if err != nil {
		alert.ShowBannerError(wnd, err)
	}

	if optUsr.IsNone() {
		return alert.BannerError(os.ErrNotExist)
	}

	usr := optUsr.Unwrap()
	presentPasswordChange := core.AutoState[bool](wnd)
	sections := profileSections(wnd, pages, usr, findMyRoles, presentPasswordChange, consent)
	if fn, ok := core.FromContext[ProfileSections](wnd.Context(), ""); ok && fn != nil {
		sections = fn(wnd, sections)
	}

	views := []core.View{
		passwordChangeDialog(wnd, changeMyPassword, presentPasswordChange),
		ui.H1("Mein Profil"),
	}

	for _, section := range sections {
		if v := profileSectionView(section); v != nil {
			views = append(views, v)
		}
	}

	width := ui.L560
	if w, ok := core.FromContext[ProfileWidth](wnd.Context(), ""); ok && w != "" {
		width = ui.Length(w)
	}

	return ui.VStack(views...).Gap(ui.L20).
		Alignment(ui.Leading).
		Frame(ui.Frame{Width: width, MaxWidth: "100%"})
}

// profileSections are nago's sections of the profile page: SectionProfile with EntryProfileCard and
// SectionProfileActions with an entry for each consent, which is not required, and EntryProfilePassword. The actions
// have no entries for a user of a single sign-on.
func profileSections(wnd core.Window, pages Pages, usr user.User, findMyRoles role.FindMyRoles, presentPasswordChange *core.State[bool], consentFn user.Consent) []Section {
	sections := []Section{
		{
			ID:      SectionProfile,
			Entries: []Entry{{ID: EntryProfileCard, View: profileCard(wnd, pages, usr, findMyRoles)}},
		},
		{ID: SectionProfileActions},
	}

	if !usr.SSO() {
		sections[1].Entries = actionEntries(wnd, presentPasswordChange, usr, consentFn)
	}

	return sections
}

// profileSectionView renders a section of the profile page: its entries, those of SectionProfileActions as a list,
// within a card with the title, if it has one. A section without entries is nil.
func profileSectionView(section Section) core.View {
	if len(section.Entries) == 0 {
		return nil
	}

	entries := make([]core.View, 0, len(section.Entries))
	for _, entry := range section.Entries {
		entries = append(entries, entry.View)
	}

	var body core.View
	if section.ID == SectionProfileActions {
		body = list.List(entries...).Frame(ui.Frame{}.FullWidth())
	} else {
		body = ui.VStack(entries...).Alignment(ui.Leading).Gap(ui.L16).FullWidth()
	}

	if section.Title != "" {
		body = cardlayout.Card(section.Title).Body(body).Frame(ui.Frame{}.FullWidth())
	}

	return ui.VStack(body).ID(string(section.ID)).Alignment(ui.Leading).FullWidth()
}

func passwordChangeDialog(wnd core.Window, changeMyPassword user.ChangeMyPassword, presentPasswordChange *core.State[bool]) core.View {
	if !presentPasswordChange.Get() {
		// security note: purge our states below, if dialog is not visible
		return nil
	}

	oldPassword := core.AutoState[string](wnd)
	password0 := core.AutoState[string](wnd)
	password1 := core.AutoState[string](wnd)
	errMsg := core.AutoState[error](wnd)
	oldPwdErrMsg := core.AutoState[string](wnd)
	newPwdErrMsg := core.AutoState[string](wnd)

	strength := user.CalculatePasswordStrength(password0.Get())
	body := ui.VStack(
		ui.If(errMsg.Get() != nil, ui.VStack(alert.BannerError(errMsg.Get())).Padding(ui.Padding{Bottom: ui.L20})),
		ui.PasswordField("Altes Passwort", oldPassword.Get()).
			ID("nago-password"). //this is the same ID as in package uilogin
			AutoComplete(false).
			InputValue(oldPassword).
			ErrorText(oldPwdErrMsg.Get()).
			Frame(ui.Frame{}.FullWidth()),

		ui.HLine(),
		ui.PasswordField("Neues Passwort", password0.Get()).
			AutoComplete(false).
			InputValue(password0).
			ErrorText(newPwdErrMsg.Get()).
			Frame(ui.Frame{}.FullWidth()),
		ui.Space(ui.L16),

		ui.PasswordField("Neues Passwort wiederholen", password1.Get()).
			AutoComplete(false).
			InputValue(password1).
			ErrorText(newPwdErrMsg.Get()).
			Frame(ui.Frame{}.FullWidth()),

		ui.Space(ui.L16),

		PasswordStrengthView(wnd, strength),
	).FullWidth()

	return alert.Dialog("Passwort ändern", body, presentPasswordChange, alert.Cancel(func() {
		errMsg.Set(nil)
		oldPassword.Set("")
		password0.Set("")
		password1.Set("")
	}),
		alert.Width(ui.L560),
		alert.Custom(
			func(close func(closeDlg bool)) core.View {
				return ui.PrimaryButton(func() {
					errMsg.Set(nil)
					oldPwdErrMsg.Set("")
					newPwdErrMsg.Set("")

					if err := changeMyPassword(wnd.Subject(), user.Password(oldPassword.Get()), user.Password(password0.Get()), user.Password(password1.Get())); err != nil {

						switch {
						case errors.Is(err, user.NewPasswordMustBeDifferentFromOldPasswordErr):
							newPwdErrMsg.Set("Das alte und das neue Kennwort müssen sich unterscheiden.")
						case errors.Is(err, user.PasswordsDontMatchErr):
							newPwdErrMsg.Set("Die Passwörter stimmen nicht überein")
						case errors.Is(err, user.InvalidOldPasswordErr):
							oldPwdErrMsg.Set("Das alte Kennwort ist falsch.")
						default:
							errMsg.Set(err)
						}

						return
					}

					// security note: purge passwords from memory
					oldPassword.Set("")
					password0.Set("")
					password1.Set("")

					close(true)
				}).Enabled(strength.Acceptable).Title("Passwort ändern")

			},
		))
}

// actionEntries are the entries of SectionProfileActions: a toggle for each consent, which is not required, and the
// change of the password, if presentPasswordChange is not nil.
func actionEntries(wnd core.Window, presentPasswordChange *core.State[bool], usr user.User, consentFn user.Consent) []Entry {
	cfgUsers := core.GlobalSettings[user.Settings](wnd)

	var entries []Entry
	for _, consentOption := range cfgUsers.Consents {
		if consentOption.Required {
			// not clear, how to handle this. Some information must never be changed or confirmed again, like
			// min age. But others, like changed terms and conditions, must be approved again.
			continue
		}

		acceptedState := core.StateOf[bool](wnd, string(consentOption.ID)).Init(func() bool {
			return consent.HasApproved(usr.Consents, consentOption.ID)
		}).Observe(func(newValue bool) {
			var status consent.Status
			if newValue {
				status = consent.Approved
			}

			action := consent.Action{
				Location: string(wnd.Path()),
				Status:   status,
			}

			if err := consentFn(wnd.Subject(), usr.ID, consentOption.ID, action); err != nil {
				alert.ShowBannerError(wnd, err)
				return
			}
		})

		entries = append(entries, Entry{
			ID: EntryProfileConsent(consentOption.ID),
			View: list.Entry().
				Headline(consentOption.Profile.Label).
				SupportingText(consentOption.Profile.SupportingText).
				Trailing(ui.Toggle(acceptedState.Get()).InputChecked(acceptedState)),
		})
	}

	if presentPasswordChange != nil {
		entries = append(entries, Entry{
			ID: EntryProfilePassword,
			View: list.Entry().
				Headline("Passwort ändern").
				Action(func() {
					presentPasswordChange.Set(true)
				}).
				Frame(ui.Frame{Height: ui.L48}.FullWidth()).
				Trailing(ui.ImageIcon(heroSolid.ChevronRight)),
		})
	}

	return entries
}

// actionCard is the list of the consents of the user uid, and the change of the password, if presentPasswordChange
// is not nil, e.g. for the edit of a user by an administrator.
func actionCard(wnd core.Window, presentPasswordChange *core.State[bool], uid user.ID, findUserByID user.FindByID, consentFn user.Consent) core.View {
	optUsr, err := findUserByID(wnd.Subject(), uid)
	if err != nil {
		alert.ShowBannerError(wnd, err)
	}

	if optUsr.IsNone() {
		return alert.BannerError(os.ErrNotExist)
	}

	var views []core.View
	for _, entry := range actionEntries(wnd, presentPasswordChange, optUsr.Unwrap(), consentFn) {
		views = append(views, entry.View)
	}

	return list.List(views...).Frame(ui.Frame{}.FullWidth())
}

func profileCard(wnd core.Window, pages Pages, usr user.User, findMyRoles role.FindMyRoles) core.View {
	contact := usr.Contact
	var myRoleNames []string
	for myRole, err := range findMyRoles(wnd.Subject()) {
		if err != nil {
			return alert.BannerError(err)
		}

		myRoleNames = append(myRoleNames, myRole.Name)
	}

	if len(myRoleNames) == 0 {
		myRoleNames = append(myRoleNames, "Kein Rollenmitglied")
	}

	var avatarImg core.View
	if contact.Avatar == "" {
		avatarImg = avatar.Text(wnd.Subject().Name()).Size(ui.L144)
	} else {
		avatarImg = avatar.URI(httpimage.URI(contact.Avatar, image.FitCover, 144, 144)).Size(ui.L144)
	}

	var tmpDetailsViews []core.View

	tmpDetailsViews = append(tmpDetailsViews, ui.Text(wnd.Subject().Name()).Font(ui.SubTitle))
	if contact.Position != "" {
		tmpDetailsViews = append(tmpDetailsViews, ui.Text(contact.Position))
	}

	if contact.CompanyName != "" {
		tmpDetailsViews = append(tmpDetailsViews, ui.Text(contact.CompanyName))
	}

	if adr := xstrings.Join2(" ", contact.PostalCode, contact.City); adr != "" {
		tmpDetailsViews = append(tmpDetailsViews, ui.Text(adr))
	}

	if contact.LinkedIn != "" || contact.Website != "" {
		tmpDetailsViews = append(tmpDetailsViews, ui.HStack(
			ui.If(contact.LinkedIn != "", ui.SecondaryButton(func() {
				core.HTTPOpen(wnd.Navigation(), core.HTTPify(contact.LinkedIn), "_blank")
			}).AccessibilityLabel("LinkedIn").
				PreIcon(flowbiteSolid.Linkedin)),
			ui.If(contact.Website != "", ui.SecondaryButton(func() {
				core.HTTPOpen(wnd.Navigation(), core.HTTPify(contact.Website), "_blank")
			}).AccessibilityLabel("Webseite").
				PreIcon(heroSolid.GlobeEuropeAfrica)),
		).Gap(ui.L8).Padding(ui.Padding{Top: ui.L4}))
	}

	contactDetails := ui.VStack(
		tmpDetailsViews...,
	).Alignment(ui.Leading)

	var editHint string
	if usr.SSO() {
		editHint = StrSSOUserCannotEditProfile.Get(wnd)
	}

	return ui.VStack(
		ui.HStack(
			ui.Text(strings.Join(myRoleNames, ", "))).
			FullWidth().
			Alignment(ui.Leading).
			BackgroundColor(ui.ColorCardTop).
			Padding(ui.Padding{}.Horizontal(ui.L20).Vertical(ui.L12)),
		ui.VStack(
			ui.HStack(
				avatarImg,
				contactDetails,
			).Gap(ui.L20),
			ui.HLineWithColor(ui.ColorAccent),
			ui.HStack(
				ui.SecondaryButton(func() {
					wnd.Navigation().ForwardTo(pages.MyContact, nil)
				}).Title(rstring.ActionEdit.Get(wnd)).Enabled(!usr.SSO()).AccessibilityLabel(editHint),
			).Alignment(ui.Trailing).
				FullWidth(),
		).Alignment(ui.Leading).
			FullWidth().
			Padding(ui.Padding{Bottom: ui.L20}.Horizontal(ui.L20)),
	).Alignment(ui.Leading).
		FullWidth().
		Gap(ui.L20).
		BackgroundColor(ui.ColorCardBody).
		Border(ui.Border{}.Radius(ui.L16))
}
