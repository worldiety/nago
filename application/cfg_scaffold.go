// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	_ "embed"
	"slices"
	"strings"

	"go.wdy.de/nago/application/image"
	httpimage "go.wdy.de/nago/application/image/http"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/role"
	uisession "go.wdy.de/nago/application/session/ui"
	"go.wdy.de/nago/application/theme"
	uiuser "go.wdy.de/nago/application/user/ui"
	"go.wdy.de/nago/auth"
	flowbiteOutline "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui/avatar"
	"go.wdy.de/nago/presentation/ui/footer"

	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/tracking"
)

var (
	StrSwitchTheme = core.DefaultStr("scaffold.switch-theme", "Switch theme", "Farbschema wechseln")
)

type MenuEntryBuilder struct {
	parent               *ScaffoldBuilder
	icon                 core.SVG
	customView           core.View
	title                string
	dst                  core.NavigationPath
	justAuthenticated    bool
	action               func(wnd core.Window)
	oneOfAuthorizedPerms []permission.ID
	onlyPublic           bool
	oneOfRoles           []role.ID
	submenu              *SubMenuBuilder
	dyn                  func(wnd core.Window, entry *MenuEntryBuilder)
}

func (b *MenuEntryBuilder) OneOf(perms ...permission.ID) *ScaffoldBuilder {
	b.oneOfAuthorizedPerms = append(b.oneOfAuthorizedPerms, perms...)
	return b.parent
}

func (b *MenuEntryBuilder) OneOfRole(roles ...role.ID) *ScaffoldBuilder {
	b.oneOfRoles = append(b.oneOfRoles, roles...)
	return b.parent
}

func (b *MenuEntryBuilder) Private() *ScaffoldBuilder {
	b.justAuthenticated = true
	return b.parent
}

// Public shows this entry for authenticated and non-authenticated users. See also [MenuEntryBuilder.OnlyPublic]
// and [MenuEntryBuilder.Private] and [MenuEntryBuilder.PublicOnly].
func (b *MenuEntryBuilder) Public() *ScaffoldBuilder {
	return b.parent
}

func (b *MenuEntryBuilder) PublicOnly() *ScaffoldBuilder {
	b.onlyPublic = true
	return b.parent
}

func (b *MenuEntryBuilder) Dynamic(fn func(wnd core.Window, entry *MenuEntryBuilder)) *ScaffoldBuilder {
	b.dyn = fn
	return b.parent
}

func (b *MenuEntryBuilder) Icon(icon core.SVG) *MenuEntryBuilder {
	b.icon = icon
	return b
}

func (b *MenuEntryBuilder) Custom(view core.View) *MenuEntryBuilder {
	b.customView = view
	return b
}

func (b *MenuEntryBuilder) Title(title string) *MenuEntryBuilder {
	b.title = title
	return b
}

func (b *MenuEntryBuilder) Forward(dst core.NavigationPath) *MenuEntryBuilder {
	b.dst = dst
	return b
}

func (b *MenuEntryBuilder) Action(fn func(wnd core.Window)) *MenuEntryBuilder {
	b.action = fn
	return b
}

// menuEntryVisible applies the visibility rules of a menu entry or sub menu entry for the given subject.
func menuEntryVisible(subject auth.Subject, justAuthenticated, onlyPublic bool, oneOfPerms []permission.ID, oneOfRoles []role.ID) bool {
	if justAuthenticated && !subject.Valid() {
		return false
	}

	if onlyPublic && subject.Valid() {
		return false
	}

	if len(oneOfPerms) > 0 && !auth.OneOf(subject, oneOfPerms...) {
		return false
	}

	if len(oneOfRoles) > 0 && !slices.ContainsFunc(oneOfRoles, subject.HasRole) {
		return false
	}

	return true
}

type SubMenuBuilder struct {
	parent  *MenuEntryBuilder
	entries []*SubMenuEntryBuilder
}

func (b *SubMenuBuilder) Title(title string) *SubMenuBuilder {
	b.parent.title = title
	return b
}

func (b *SubMenuBuilder) Icon(icon core.SVG) *SubMenuBuilder {
	b.parent.icon = icon
	return b
}

func (b *SubMenuBuilder) MenuEntry() *SubMenuEntryBuilder {
	e := &SubMenuEntryBuilder{
		parent: b,
	}

	b.entries = append(b.entries, e)

	return e
}

func (b *SubMenuBuilder) OneOf(perms ...permission.ID) *ScaffoldBuilder {
	b.parent.oneOfAuthorizedPerms = append(b.parent.oneOfAuthorizedPerms, perms...)
	return b.parent.parent
}

func (b *SubMenuBuilder) OneOfRole(roles ...role.ID) *ScaffoldBuilder {
	b.parent.oneOfRoles = append(b.parent.oneOfRoles, roles...)
	return b.parent.parent
}

func (b *SubMenuBuilder) Private() *ScaffoldBuilder {
	b.parent.justAuthenticated = true
	return b.parent.parent
}

// Public shows this entry for authenticated and non-authenticated users. See also [MenuEntryBuilder.OnlyPublic]
// and [MenuEntryBuilder.Private] and [MenuEntryBuilder.PublicOnly].
func (b *SubMenuBuilder) Public() *ScaffoldBuilder {
	return b.parent.parent
}

func (b *SubMenuBuilder) PublicOnly() *ScaffoldBuilder {
	b.parent.onlyPublic = true
	return b.parent.parent
}

type SubMenuEntryBuilder struct {
	parent               *SubMenuBuilder
	title                string
	dst                  core.NavigationPath
	justAuthenticated    bool
	action               func(wnd core.Window)
	oneOfAuthorizedPerms []permission.ID
	onlyPublic           bool
	oneOfRoles           []role.ID
}

func (b *SubMenuEntryBuilder) Title(title string) *SubMenuEntryBuilder {
	b.title = title
	return b
}

func (b *SubMenuEntryBuilder) Forward(dst core.NavigationPath) *SubMenuEntryBuilder {
	b.dst = dst
	return b
}

func (b *SubMenuEntryBuilder) Action(fn func(wnd core.Window)) *SubMenuEntryBuilder {
	b.action = fn
	return b
}

func (b *SubMenuEntryBuilder) OneOf(perms ...permission.ID) *SubMenuBuilder {
	b.oneOfAuthorizedPerms = append(b.oneOfAuthorizedPerms, perms...)
	return b.parent
}

func (b *SubMenuEntryBuilder) OneOfRole(roles ...role.ID) *SubMenuBuilder {
	b.oneOfRoles = append(b.oneOfRoles, roles...)
	return b.parent
}

func (b *SubMenuEntryBuilder) Private() *SubMenuBuilder {
	b.justAuthenticated = true
	return b.parent
}

// Public shows this entry for authenticated and non-authenticated users. See also [MenuEntryBuilder.OnlyPublic]
// and [MenuEntryBuilder.Private] and [MenuEntryBuilder.PublicOnly].
func (b *SubMenuEntryBuilder) Public() *SubMenuBuilder {
	return b.parent
}

func (b *SubMenuEntryBuilder) PublicOnly() *SubMenuBuilder {
	b.onlyPublic = true
	return b.parent
}

type ScaffoldBuilder struct {
	cfg                     *Configurator
	alignment               ui.ScaffoldAlignment
	menu                    []*MenuEntryBuilder
	fnMenu                  func(wnd core.Window, menu []ui.ScaffoldMenuEntry) []ui.ScaffoldMenuEntry
	logoClick               func(wnd core.Window)
	logoImage               ui.DecoredView
	showLogin               bool
	breakpoint              *int
	footer                  core.View
	enableAutoFooter        bool
	footerBackgroundColor   ui.Color
	footerTextColor         ui.Color
	disableContentPaddingOn []core.NavigationPath
	height                  ui.Length
}

func (c *Configurator) NewScaffold() *ScaffoldBuilder {
	return &ScaffoldBuilder{
		cfg:       c,
		alignment: ui.ScaffoldAlignmentTop,

		showLogin:        true,
		enableAutoFooter: true,
		logoClick: func(wnd core.Window) {
			wnd.Navigation().ForwardTo(".", nil)
		},
	}
}

// Breakpoint sets the window width, from which the scaffold shows its navigation bar or sidebar instead of the
// burger menu, see [ui.TScaffold.Breakpoint]. Pages ask for it using [ui.ScaffoldMenuBarVisible].
func (b *ScaffoldBuilder) Breakpoint(breakpoint int) *ScaffoldBuilder {
	b.breakpoint = &breakpoint
	return b
}

func (b *ScaffoldBuilder) Login(show bool) *ScaffoldBuilder {
	b.showLogin = show
	return b
}

func (b *ScaffoldBuilder) Alignment(alignment ui.ScaffoldAlignment) *ScaffoldBuilder {
	b.alignment = alignment
	return b
}

func (b *ScaffoldBuilder) Height(height ui.Length) *ScaffoldBuilder {
	b.height = height
	return b
}

// Logo sets an already allocated (image) component as the menubar image. Note, that you should match the height
// of 6rem or [ui.L96]. Also see [ui.TImage.EmbedAdaptive] to support light and dark mode switching automatically.
// See [ScaffoldBuilder.LogoAction] to declare a listener which receives [core.Window] for navigation.
func (b *ScaffoldBuilder) Logo(image ui.DecoredView) *ScaffoldBuilder {
	b.logoImage = image
	return b
}

func (b *ScaffoldBuilder) Footer(footer core.View) *ScaffoldBuilder {
	b.footer = footer
	b.enableAutoFooter = false
	return b
}

// FooterBackgroundColor is only applied for the automatically generated footer and not if a custom component
// is configured by user [ScaffoldBuilder.Footer].
func (b *ScaffoldBuilder) FooterBackgroundColor(color ui.Color) *ScaffoldBuilder {
	b.footerBackgroundColor = color
	return b
}

// FooterTextColor is only applied for the automatically generated footer and not if a custom component
// is configured by user [ScaffoldBuilder.Footer].
func (b *ScaffoldBuilder) FooterTextColor(color ui.Color) *ScaffoldBuilder {
	b.footerTextColor = color
	return b
}

// LogoAction allows a forward declaration using a function callback with the current window.
// By default, the [ScaffoldBuilder] applies an action to navigate forward to
// the index root view (which is .) but this behavior can be disabled by setting a nil function here.
func (b *ScaffoldBuilder) LogoAction(fn func(wnd core.Window)) *ScaffoldBuilder {
	b.logoClick = fn
	return b
}

// SubmenuEntry configures a new entry with a single level sub menu. The ora design guidelines do not
// specify more levels.
func (b *ScaffoldBuilder) SubmenuEntry(fn func(menu *SubMenuBuilder)) *ScaffoldBuilder {
	e := &MenuEntryBuilder{parent: b}
	b.menu = append(b.menu, e)

	if fn != nil {
		subMenu := &SubMenuBuilder{
			parent: e,
		}
		fn(subMenu)
		e.submenu = subMenu
	}

	return b
}

func (b *ScaffoldBuilder) MenuEntry() *MenuEntryBuilder {
	e := &MenuEntryBuilder{parent: b}
	b.menu = append(b.menu, e)
	return e
}

// Menu allows to configure a dynamic menu which is evaluated on every render.
func (b *ScaffoldBuilder) Menu(fn func(wnd core.Window, menu []ui.ScaffoldMenuEntry) []ui.ScaffoldMenuEntry) *ScaffoldBuilder {
	b.fnMenu = fn
	return b
}

// NoFooterContentPadding disables the footers content padding on the given paths.
func (b *ScaffoldBuilder) NoFooterContentPadding(paths ...core.NavigationPath) *ScaffoldBuilder {
	b.disableContentPaddingOn = paths
	return b
}

func (b *ScaffoldBuilder) name() string {
	return b.cfg.applicationName
}

// Decorator is a builder terminal and returns a decorator-like function. A custom breakpoint is registered as
// [ui.ScaffoldBreakpoint], so that pages can ask for it with [ui.ScaffoldMenuBarVisible] already while their view
// is built, which happens before the decorator runs.
func (b *ScaffoldBuilder) Decorator() func(wnd core.Window, view core.View) core.View {
	// without a custom breakpoint, ui.ScaffoldMenuBarVisible falls back to the default by itself
	if b.breakpoint != nil && *b.breakpoint > 0 {
		b.cfg.AddContextValue(core.ContextValue("", ui.ScaffoldBreakpoint(*b.breakpoint)))
	}

	return func(wnd core.Window, view core.View) core.View {
		themeCfg := core.GlobalSettings[theme.Settings](wnd)

		var logo core.View
		if b.logoImage != nil {
			//logo = ui.HStack(b.logoImage).Frame(ui.Frame{}.Size("", "6rem"))
			logo = b.logoImage
		} else {
			logo = ui.Image().
				Adaptive(themeCfg.PageLogoLight, themeCfg.PageLogoDark).
				ObjectFit(ui.FitContain).
				AccessibilityLabel(themeCfg.PageLogoAltText).
				Frame(ui.Frame{Height: ui.L80})
		}

		var menu []ui.ScaffoldMenuEntry

		for _, entry := range b.menu {
			if entry.dyn != nil {
				entry.dyn(wnd, entry)
			}

			if !menuEntryVisible(wnd.Subject(), entry.justAuthenticated, entry.onlyPublic, entry.oneOfAuthorizedPerms, entry.oneOfRoles) {
				continue
			}

			icoSize := ui.L24
			if entry.title == "" {
				icoSize = ui.L40
			}

			eTitle := entry.title
			if strings.HasPrefix(eTitle, "@") {
				eTitle = wnd.Bundle().Resolve(eTitle)
			}

			sentry := ui.ScaffoldMenuEntry{
				Icon:  ui.If(entry.icon != nil, ui.Image().Embed(entry.icon).Frame(ui.Frame{}.Size(icoSize, icoSize))),
				Title: eTitle,
				Action: func() {
					if entry.action != nil {
						entry.action(wnd)
					}

					if entry.dst != "" {
						wnd.Navigation().ForwardTo(entry.dst, nil)
					}
				},
				MarkAsActiveAt: entry.dst,
			}

			if entry.customView != nil {
				sentry.CustomView = entry.customView
			}

			if entry.submenu != nil {
				sentry.Action = nil
				for _, subentry := range entry.submenu.entries {
					if !menuEntryVisible(wnd.Subject(), subentry.justAuthenticated, subentry.onlyPublic, subentry.oneOfAuthorizedPerms, subentry.oneOfRoles) {
						continue
					}

					sentry.Menu = append(sentry.Menu, ui.ScaffoldMenuEntry{
						Title: subentry.title,
						Action: func() {
							if subentry.action != nil {
								subentry.action(wnd)
							}

							if subentry.dst != "" {
								wnd.Navigation().ForwardTo(subentry.dst, nil)
							}
						},
						MarkAsActiveAt: subentry.dst,
					})
				}
			}

			menu = append(menu, sentry)
		}

		if b.fnMenu != nil {
			menu = b.fnMenu(wnd, menu)
		}

		isMobile := wnd.Info().SizeClass == core.SizeClassSmall

		menuDialogPresented := ScaffoldUserMenuPresentedState(wnd)

		if sessionManagement := b.cfg.sessionManagement; !isMobile && sessionManagement != nil && b.showLogin {
			if !wnd.Subject().Valid() {
				entry := ui.ForwardScaffoldMenuEntry(wnd, flowbiteOutline.ArrowLeftToBracket, "Anmelden", sessionManagement.Pages.Login)
				entry.Action = func() {
					b.forwardToLogin(wnd)
				}
				menu = append(menu, entry)
			} else {
				menu = append(menu, ui.ScaffoldMenuEntry{
					Icon: b.avatarIcon(wnd),
					Action: func() {
						menuDialogPresented.Set(true)
					},
				})
			}
		}

		var scaffold = ui.Scaffold(b.alignment).Body(
			ui.VStack(
				ui.WindowTitle(b.name()),
				ui.If(b.cfg.sessionManagement != nil, b.profileDialog(wnd, menuDialogPresented, isMobile)),

				view,
				alert.BannerMessages(wnd),
				tracking.SupportRequestDialog(wnd), // be the last one, to guarantee to be on top
			).FullWidth(),
		).
			BottomView(b.profileButton(wnd, menuDialogPresented)).
			Logo(ui.HStack(logo).Action(b.logoActionClick(wnd)).Frame(ui.Frame{Height: ui.L96})).
			Menu(menu...).Height(b.height)

		if b.breakpoint != nil {
			scaffold = scaffold.Breakpoint(*b.breakpoint)
		}

		fullBody := slices.Contains(b.cfg.bodyFullSize, wnd.Path())
		scaffold = scaffold.BodyFullSize(fullBody)

		noFooter := b.cfg.noFooter
		if len(noFooter) == 0 || (len(noFooter) > 0 && !slices.Contains(noFooter, wnd.Path())) {
			if b.footer != nil {
				scaffold = scaffold.Footer(b.footer)
			} else if b.enableAutoFooter {

				autoFooter := footer.Footer().
					Logo(ui.Image().Adaptive(themeCfg.PageLogoLight, themeCfg.PageLogoDark).ObjectFit(ui.FitContain).AccessibilityLabel(themeCfg.PageLogoAltText).Frame(ui.Frame{Height: ui.L64})).
					Impress(themeCfg.Impress).
					PrivacyPolicy(themeCfg.PrivacyPolicy).
					TermsOfUse(themeCfg.TermsOfUse).
					ProviderName(themeCfg.ProviderName).
					TextColor(b.footerTextColor).
					BackgroundColor(b.footerBackgroundColor).
					Slogan(themeCfg.Slogan).
					GeneralTermsAndConditions(themeCfg.GeneralTermsAndConditions)

				if slices.Contains(b.disableContentPaddingOn, wnd.Path()) {
					autoFooter = autoFooter.ContentPadding("")
				}

				scaffold = scaffold.Footer(autoFooter)
			}
		}

		return scaffold
	}
}

func ScaffoldUserMenuPresentedState(wnd core.Window) *core.State[bool] {
	return core.StateOf[bool](wnd, "nago.scaffold.user.menu.presented")
}

func (b *ScaffoldBuilder) logoActionClick(wnd core.Window) func() {
	if b.logoClick == nil {
		return nil
	}

	return func() {
		b.logoClick(wnd)
	}
}

// forwardToLogin leads to the login page, which leads back to the current page, see [NoLoginReturn].
func (b *ScaffoldBuilder) forwardToLogin(wnd core.Window) {
	var values core.Values
	if !b.cfg.RootViewMetaOf(wnd.Path()).NoLoginReturn {
		values = uisession.ReturnTo(wnd.Path(), wnd.Values())
	}

	wnd.Navigation().ForwardTo(b.cfg.sessionManagement.Pages.Login, values)
}

func (b *ScaffoldBuilder) profileDialog(wnd core.Window, state *core.State[bool], isMobile bool) core.View {
	var opts []alert.Option
	// TODO read how many impress, gtc etc entries we have and if we have all 4 use alert.Large
	if !isMobile && wnd.Info().Height > 600 {
		opts = append(opts, alert.Alignment(ui.TopTrailing), alert.ModalPadding(ui.Padding{}.All(ui.L80)))
	}

	return uiuser.AccountDialog(wnd, state, opts...)
}

func (b *ScaffoldBuilder) avatarIcon(wnd core.Window) core.View {
	if id := wnd.Subject().Avatar(); id != "" {
		return avatar.URI(httpimage.URI(image.ID(id), image.FitCover, 40, 40))
	} else {
		return avatar.Text(wnd.Subject().Name()).Size(ui.L40)
	}
}

func (b *ScaffoldBuilder) profileButton(wnd core.Window, menuPresentedState *core.State[bool]) core.View {
	buttonStack := func(callback func(), title string, leading core.View) core.View {
		return ui.HStack(
			leading,
			ui.Text(title),
		).
			Action(callback).
			Alignment(ui.Leading).
			Gap(ui.L16).
			HoveredBackgroundColor(ui.M7.WithTransparency(75)).
			Padding(ui.Padding{}.All(ui.L16)).
			Frame(ui.Frame{MinHeight: "3.5rem"}.FullWidth()).
			Border(ui.Border{}.Radius("1.75rem"))
	}

	if sessionManagement := b.cfg.sessionManagement; sessionManagement != nil && b.showLogin {
		if !wnd.Subject().Valid() {
			return buttonStack(func() {
				b.forwardToLogin(wnd)
			}, "Anmelden", ui.ImageIcon(flowbiteOutline.ArrowLeftToBracket).Frame(ui.Frame{}.Size("1.125rem", "1.125rem")))
		} else {
			return buttonStack(func() {
				menuPresentedState.Set(true)
			}, "Mein Profil", b.avatarIcon(wnd))
		}
	}

	return ui.Spacer()
}
