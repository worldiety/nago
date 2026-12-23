// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uidrive

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"

	"github.com/worldiety/i18n"
	"github.com/worldiety/i18n/date"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/drive"
	"go.wdy.de/nago/application/localization/rstring"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/xstrings"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/breadcrumb"
	"go.wdy.de/nago/presentation/ui/dataview"
	"go.wdy.de/nago/presentation/ui/pager"
	"golang.org/x/text/language"
)

var (
	StrName                 = i18n.MustString("nago.drive.table.filename", i18n.Values{language.English: "Name", language.German: "Name"})
	StrCreateDirectory      = i18n.MustString("nago.drive.create_directory", i18n.Values{language.English: "Create folder", language.German: "Ordner erstellen"})
	StrUploadFile           = i18n.MustString("nago.drive.upload_file", i18n.Values{language.English: "Upload File", language.German: "Datei hochladen"})
	StrDialogCreateDirTitle = i18n.MustString("nago.drive.dialog.create_directory_title", i18n.Values{language.English: "Create a folder", language.German: "Einen Ordner erstellen"})
	StrDialogEnterDirName   = i18n.MustString("nago.drive.dialog.enter_directory_name", i18n.Values{language.English: "Enter your folder name", language.German: "Name des Ordners eingeben"})
	StrFileSize             = i18n.MustString("nago.drive.table.filesize", i18n.Values{language.English: "File size", language.German: "Größe"})
	StrMyFiles              = i18n.MustString("nago.drive.my_files", i18n.Values{language.English: "My files", language.German: "Meine Dateien"})
	StrAnonymous            = i18n.MustString("nago.drive.anonymous", i18n.Values{language.English: "Anonymous", language.German: "Anonym"})
	StrUploadFolder         = i18n.MustString("nago.drive.upload_folder", i18n.Values{language.English: "Upload folder", language.German: "Ordner hochladen"})
	StrUploadDropX          = i18n.MustVarString("nago.drive.upload_drop_x", i18n.Values{language.English: "Drop here to upload into “{name}”", language.German: "Hier ablegen, um in „{name}“ hochzuladen"})
	StrUploadSuccessTitle   = i18n.MustString("nago.drive.upload.success_title", i18n.Values{language.English: "Upload success", language.German: "Upload erfolgreich"})
	StrUploadSuccessX       = i18n.MustVarString("nago.drive.upload.success_x", i18n.Values{language.English: "File {name} has been uploaded successfully.", language.German: "Die Datei {name} wurde erfolgreich hochgeladen."})
	StrDialogDeleteTitle    = i18n.MustString("nago.drive.dialog.delete_title", i18n.Values{language.English: "Deletes Files", language.German: "Dateien löschen"})
	StrDialogDeleteDescX    = i18n.MustQuantityString(
		"nago.drive.dialog.delete_desc",
		i18n.QValues{
			language.English: i18n.Quantities{One: "Delete the selected file?", Other: "Delete {amount} files?"},
			language.German:  i18n.Quantities{One: "Soll die ausgewählte Datei unwiderruflich gelöscht werden?", Other: "Sollen {amount} Dateien unwiderruflich gelöscht werden?"},
		},
	)

	StrDialogRenameTitle       = i18n.MustString("nago.drive.dialog.rename_title", i18n.Values{language.English: "Rename file", language.German: "Datei umbenennen"})
	StrDialogRenameDesc        = i18n.MustString("nago.drive.dialog.rename_desc", i18n.Values{language.English: "Enter your new name", language.German: "Den neuen Dateinamen eingeben"})
	StrDialogRenameInvalidName = i18n.MustString("nago.drive.dialog.rename_invalid", i18n.Values{language.English: "The file name is invalid. Keep below 255 chars and use less special characters.", language.German: "Der Dateiname ist ungültig. Namen länger als 255 Zeichen sind nicht erlaubt genauso wie verschiedene Sonderzeichen."})

	StrActionMove         = i18n.MustString("nago.drive.action.move", i18n.Values{language.English: "Move to", language.German: "Verschieben nach"})
	StrDialogMoveTitle    = i18n.MustString("nago.drive.dialog.move_title", i18n.Values{language.English: "Move to", language.German: "Verschieben nach"})
	StrDialogMoveConfirm  = i18n.MustString("nago.drive.dialog.move_confirm", i18n.Values{language.English: "Move here", language.German: "Hierher verschieben"})
	StrDialogMoveEmptyDir = i18n.MustString("nago.drive.dialog.move_empty_dir", i18n.Values{language.English: "This folder contains no subfolders.", language.German: "Dieser Ordner enthält keine Unterordner."})
	StrDialogMoveSuccessX = i18n.MustQuantityString(
		"nago.drive.dialog.move_success",
		i18n.QValues{
			language.English: i18n.Quantities{One: "Moved 1 element.", Other: "Moved {amount} elements."},
			language.German:  i18n.Quantities{One: "1 Element verschoben.", Other: "{amount} Elemente verschoben."},
		},
	)
)

type TDrive struct {
	breadcrumbs        []drive.FID
	frame              ui.Frame
	onNavigate         func(drive.File)
	current            *core.State[drive.FID]
	stat               func(id drive.FID) (option.Opt[drive.File], error)
	canCreateFile      func(parentDir drive.File) bool
	canCreateDirectory func(parentDir drive.File) bool
	mkdir              func(parentDir drive.File, name string) error
	actionDirectory    func(drive.File)
	actionFile         func(drive.File)
	root               drive.FID
	rootName           string
	importOptions      core.ImportFilesOptions
}

func Drive(fid *core.State[drive.FID]) TDrive {
	return TDrive{
		current: fid,
	}
}

func (c TDrive) Stat(stat func(id drive.FID) (option.Opt[drive.File], error)) TDrive {
	c.stat = stat
	return c
}

func (c TDrive) Frame(frame ui.Frame) TDrive {
	c.frame = frame
	return c
}

func (c TDrive) OnNavigate(f func(drive.File)) TDrive {
	c.onNavigate = f
	return c
}

func (c TDrive) DirectoryAction(f func(drive.File)) TDrive {
	c.actionDirectory = f
	return c
}

// FileAction overrides what happens when a regular (non-directory) file is clicked. If not set, the built-in
// full-screen preview is shown (images, videos, markdown and utf8 text; other types offer a download).
func (c TDrive) FileAction(f func(drive.File)) TDrive {
	c.actionFile = f
	return c
}

// Root defines the (virtual) root element, which marks the first element of the hierarchy.
// This allows to visualize any directory as a pseudo root element. If empty, the natural hierarchy is used.
// See also [TDrive.RootName].
func (c TDrive) Root(fid drive.FID) TDrive {
	c.root = fid
	return c
}

// ImportFilesOptions sets, what the user can upload with the buttons or by dropping it onto the drive. By default, these
// are multiple files and entire folders of any size. The ID is ignored. Without a callback, the files are stored with
// [drive.PutFiles]. With an OnCompletion, each file is stored temporarily, then OnCompletion is called and then it is put
// into the current directory, but without its folder. An OnSelect replaces all of that.
func (c TDrive) ImportFilesOptions(opts core.ImportFilesOptions) TDrive {
	c.importOptions = opts
	return c
}

// RootName sets the name of the root object. See also [TDrive.Root]. If empty and the root file has no
// name, [StrMyFiles] is used.
func (c TDrive) RootName(name string) TDrive {
	c.rootName = name
	return c
}

func (c TDrive) Breadcrumbs(breadcrumbs ...drive.FID) TDrive {
	c.breadcrumbs = breadcrumbs
	return c
}

func (c TDrive) autoInit(ctx core.RenderContext) TDrive {
	if c.canCreateDirectory == nil {
		c.canCreateDirectory = func(parentDir drive.File) bool {
			return parentDir.CanWrite(ctx.Window().Subject())
		}
	}

	if c.canCreateFile == nil {
		c.canCreateFile = func(parentDir drive.File) bool {
			return parentDir.CanWrite(ctx.Window().Subject())
		}
	}

	uc, hasUC := core.FromContext[drive.UseCases](ctx.Window().Context(), "")

	if c.stat == nil {
		c.stat = func(id drive.FID) (option.Opt[drive.File], error) {
			if hasUC {
				return uc.Stat(ctx.Window().Subject(), id)
			}

			return option.None[drive.File](), fmt.Errorf("cannot stat: drive management not found")
		}
	}

	if c.mkdir == nil {
		c.mkdir = func(parentDir drive.File, name string) error {
			if hasUC {
				if _, err := uc.MkDir(ctx.Window().Subject(), parentDir.ID, name, drive.MkDirOptions{}); err != nil {
					return err
				}

				return nil
			}

			return fmt.Errorf("cannot mkdir: drive management not found")
		}
	}

	if len(c.breadcrumbs) == 0 && c.current.Get() != "" {
		fids, err := c.calculateBreadcrumbs(c.root, c.current.Get())
		if err != nil {
			slog.Error("failed to calculate breadcrumbs", "err", err)
		}
		c.breadcrumbs = fids
	}

	if c.actionDirectory == nil {
		c.actionDirectory = func(f drive.File) {
			c.current.Set(f.ID)
		}
	}

	if c.onNavigate == nil {
		c.onNavigate = func(f drive.File) {
			c.current.Set(f.ID)
			c.current.Notify()
		}
	}

	if c.importOptions.IsZero() {
		c.importOptions = core.ImportFilesOptions{
			Multiple:    true,
			Directories: true,
		}
	}

	return c
}

func (c TDrive) Render(ctx core.RenderContext) core.RenderNode {
	c = c.autoInit(ctx)
	curDir := c.loadFile(c.current.Get()).UnwrapOr(drive.File{})

	wnd := ctx.Window()

	uc, hasUC := core.FromContext[drive.UseCases](ctx.Window().Context(), "")
	if !hasUC {
		return alert.BannerError(fmt.Errorf("drive management not found")).Render(ctx)
	}

	upload := c.uploadOptions(wnd, uc, curDir)

	return ui.FileDropArea(ui.VStack(

		ui.HStack(c.viewBreadcrumbs(wnd, c.loadFiles(c.breadcrumbs...), c.onNavigate)).Alignment(ui.Leading).FullWidth(),

		c.viewListing(
			ctx.Window(),
			uc,
			curDir,
			upload,
		),
	).
		Gap(ui.L16).
		FullWidth(), upload).
		Label(StrUploadDropX.Get(wnd, i18n.String("name", c.titleOf(wnd, curDir)))).
		Disabled(!c.canCreateFile(curDir)).
		Frame(c.frame).
		Render(ctx)
}

func (c TDrive) loadFiles(ids ...drive.FID) []drive.File {
	res := make([]drive.File, 0, len(ids))
	for _, id := range ids {
		optFile, err := c.stat(id)
		if err != nil {
			slog.Error("failed to stat drive file", "id", id, "err", err.Error())
			continue
		}

		if optFile.IsNone() {
			slog.Error("drive file is gone", "id", id)
			continue
		}

		res = append(res, optFile.Unwrap())
	}

	return res
}

func (c TDrive) loadFile(id drive.FID) option.Opt[drive.File] {
	optFile, err := c.stat(id)
	if err != nil {
		slog.Error("failed to stat drive file", "id", id, "err", err.Error())
		return option.None[drive.File]()
	}

	if optFile.IsNone() {
		slog.Error("drive file is gone", "id", id)
		return option.None[drive.File]()
	}

	return optFile
}

func (c TDrive) viewListing(wnd core.Window, uc drive.UseCases, curDir drive.File, upload core.ImportFilesOptions) core.View {

	displyName, ok := core.FromContext[user.DisplayName](wnd.Context(), "")
	if !ok {
		return alert.BannerError(fmt.Errorf("user.DisplayName not found"))
	}

	allIdents := func(yield func(drive.FID, error) bool) {
		file := c.loadFile(c.current.Get()).UnwrapOr(drive.File{})
		for id := range file.Entries.All() {
			if !yield(id, nil) {
				return
			}
		}
	}

	createDirPresented := core.StateOf[bool](wnd, string(curDir.ID)+"-mkdir-presented")
	renamePresented := core.StateOf[bool](wnd, string(curDir.ID)+"-rn-presented")
	selectedFid := core.StateOf[drive.FID](wnd, string(curDir.ID)+"-selectedfid")
	movePresented := core.StateOf[bool](wnd, string(curDir.ID)+"-mv-presented")
	moveFids := core.StateOf[[]drive.FID](wnd, string(curDir.ID)+"-mv-fids")
	previewPresented := core.StateOf[bool](wnd, string(curDir.ID)+"-preview-presented")
	previewFid := core.StateOf[drive.FID](wnd, string(curDir.ID)+"-preview-fid")

	canCreateDir := c.canCreateDirectory(curDir)
	canCreateFile := c.canCreateFile(curDir)

	var columns []dataview.Field[drive.File]

	columns = append(columns, []dataview.Field[drive.File]{

		{
			Name: "",
			Map: func(obj drive.File) core.View {
				if obj.IsDir() {
					return ui.ImageIcon(icons.Folder)
				}

				mt := obj.FileInfo.UnwrapOr(drive.FileInfo{})
				switch mt.MimeType {
				case "application/pdf":
					return ui.ImageIcon(icons.FilePdf)
				default:
					return ui.ImageIcon(icons.File)
				}
			},
			Visible: dataview.MinSizeMedium(),
		},
		{
			ID:   "fname",
			Name: StrName.Get(wnd),
			Map: func(obj drive.File) core.View {
				return ui.Text(obj.Filename).Hyphens(ui.HyphensAuto)
			},
			Comparator: func(a, b drive.File) int {
				return xstrings.CompareIgnoreCase(a.Filename, b.Filename)
			},
		},

		{
			ID:   "lastmod",
			Name: rstring.LabelChanged.Get(wnd),
			Map: func(obj drive.File) core.View {
				return ui.Text(date.Format(wnd.Locale(), date.Date, obj.ModTime())).AccessibilityLabel(date.Format(wnd.Locale(), date.Time, obj.ModTime()))
			},
			Visible: dataview.MinSizeMedium(),
			Comparator: func(a, b drive.File) int {
				return a.ModTime().Compare(b.ModTime())
			},
		},
		{
			Name: rstring.LabelChangedBy.Get(wnd),
			Map: func(obj drive.File) core.View {
				if log, ok := obj.AuditLog.Last(); ok {
					if v, ok := log.Unwrap(); ok && v.ModBy() != "" {
						return ui.Text(displyName(v.ModBy()).Displayname)
					}
				}

				return ui.Text(StrAnonymous.Get(wnd))
			},
			Visible: dataview.MinSizeLarge(),
		},
		{
			ID:   "size",
			Name: StrFileSize.Get(wnd),
			Map: func(obj drive.File) core.View {
				if obj.IsDir() {
					return ui.Text(rstring.LabelXItems.Get(wnd, float64(obj.Entries.Len()), i18n.Int("x", obj.Entries.Len())))
				}

				return ui.Text(xstrings.FormatByteSize(wnd.Locale(), obj.Size(), 1))
			},
			Visible: dataview.MinSizeMedium(),
			Comparator: func(a, b drive.File) int {
				return int(a.Size() - b.Size())
			},
		},
	}...)

	dv := dataview.FromData(
		wnd,
		dataview.Data[drive.File, drive.FID]{
			FindAll: allIdents,
			FindByID: func(id drive.FID) (option.Opt[drive.File], error) {
				return uc.Stat(wnd.Subject(), id)
			},
			Fields: columns,
		},
	).ModelOptions(pager.ModelOptions{StatePrefix: string(curDir.ID)}).
		Action(func(e drive.File) {
			if e.IsDir() {
				if c.actionDirectory != nil {
					c.actionDirectory(e)
				}
				return
			}

			// a regular file: use the custom hook if provided, otherwise open the built-in preview.
			if c.actionFile != nil {
				c.actionFile(e)
				return
			}

			previewFid.Set(e.ID)
			previewPresented.Set(true)
		}).
		CreateOptions(
			dataview.CreateOption{
				Icon: icons.FolderPlus,
				Name: StrCreateDirectory.Get(wnd),
				Action: func() error {
					createDirPresented.Set(true)
					return nil
				},
				Visible: func() bool {
					return canCreateDir
				},
			},

			dataview.CreateOption{
				Icon: icons.Upload,
				Name: StrUploadFile.Get(wnd),
				Action: func() error {
					// the browser either picks files or a folder
					files := upload
					files.ID += "-files"
					files.Directories = false
					wnd.ImportFiles(files)
					return nil
				},
				Visible: func() bool {
					return canCreateFile
				},
			},

			dataview.CreateOption{
				Icon: icons.FolderOpen,
				Name: StrUploadFolder.Get(wnd),
				Action: func() error {
					folder := upload
					folder.ID += "-folder"
					wnd.ImportFiles(folder)
					return nil
				},
				Visible: func() bool {
					return canCreateFile && upload.Directories
				},
			},
		).
		SelectOptions(
			dataview.NewSelectOptionDelete(wnd, func(selected []drive.FID) error {
				for _, file := range selected {
					if err := uc.Delete(wnd.Subject(), file, drive.DeleteOptions{
						Recursive: true,
					}); err != nil {
						return err
					}
				}

				return nil
			}),

			dataview.SelectOption[drive.FID]{
				Icon: icons.Download,
				Name: rstring.ActionDownload.Get(wnd),
				Action: func(selected []drive.FID) error {
					if len(selected) == 0 {
						// we get spurious index out of bounds panic here, don't know how to reach
						slog.Error("action exported called without any selected files")
						return nil
					}

					if len(selected) == 1 {
						optFile, err := uc.Get(wnd.Subject(), selected[0], "")
						if err != nil {
							return err
						}

						if optFile.IsNone() {
							return os.ErrNotExist
						}

						file := optFile.Unwrap()
						wnd.ExportFiles(core.ExportFilesOptions{
							ID:    string(selected[0]),
							Files: []core.File{file},
						})

						return nil
					}

					// zip export
					zip, err := uc.Zip(wnd.Subject(), selected)
					if err != nil {
						return err
					}

					wnd.ExportFiles(core.ExportFilesOptions{
						ID:    string(selected[0]),
						Files: []core.File{zip},
					})

					return nil
				},
			},

			dataview.SelectOption[drive.FID]{
				Icon: icons.Pen,
				Name: rstring.ActionRename.Get(wnd),
				Action: func(selected []drive.FID) error {
					selectedFid.Set(selected[0])
					renamePresented.Set(true)
					return nil
				},
				Visible: func(selected []drive.FID) bool {
					return len(selected) == 1
				},
			},

			dataview.SelectOption[drive.FID]{
				Icon: icons.FolderArrowRight,
				Name: StrActionMove.Get(wnd),
				Action: func(selected []drive.FID) error {
					moveFids.Set(slices.Clone(selected))
					movePresented.Set(true)
					return nil
				},
				Visible: func(selected []drive.FID) bool {
					return len(selected) >= 1
				},
			},
		).
		Search(true).
		Style(dataview.Table).
		Selection(true)

	return ui.VStack(
		dialogCreateDirectory(wnd, createDirPresented, func(name string) error {
			return c.mkdir(curDir, name)
		}),
		dialogRename(wnd, renamePresented, uc.Stat, uc.Rename, selectedFid),
		c.dialogMove(wnd, uc, movePresented, moveFids),
		c.dialogPreview(wnd, uc, previewPresented, previewFid),
		dv,
	).FullWidth()
}

// titleOf returns the name of the directory. A root has none by itself.
func (c TDrive) titleOf(wnd core.Window, dir drive.File) string {
	return cmp.Or(dir.Name(), c.rootName, StrMyFiles.Get(wnd))
}

func (c TDrive) viewBreadcrumbs(wnd core.Window, breadcrumbs []drive.File, onNavigate func(drive.File)) core.View {
	if len(breadcrumbs) == 0 {
		return nil
	}

	const maxLengthLarge = 5
	const maxLengthMedium = 4
	const maxLengthSmall = 3

	truncateLarge := wnd.Info().SizeClass >= core.SizeClassLarge && len(breadcrumbs) > maxLengthLarge
	truncateMedium := wnd.Info().SizeClass <= core.SizeClassMedium && len(breadcrumbs) > maxLengthMedium
	truncateSmall := wnd.Info().SizeClass <= core.SizeClassSmall && len(breadcrumbs) > maxLengthSmall
	mustTruncate := truncateSmall || truncateMedium || truncateLarge

	var items []ui.TMenuItem

	type viewWithTitle struct {
		title  string
		view   core.View
		action func()
	}

	var tmp []viewWithTitle
	for idx, file := range breadcrumbs {
		var action func()
		if idx < len(breadcrumbs)-1 {
			action = func() {
				if onNavigate != nil {
					onNavigate(file)
				}
			}
		}

		title := c.titleOf(wnd, file)
		tmp = append(tmp, viewWithTitle{
			title:  title,
			view:   ui.TertiaryButton(action).Title(title).AccessibilityLabel(title),
			action: action,
		})
	}

	var result []core.View
	if mustTruncate {

		if len(tmp) > 0 {
			result = append(result, tmp[0].view)
		}

		// collect items
		for i, v := range tmp {
			if i == 0 || i == len(tmp)-1 {
				continue
			}
			items = append(items, ui.MenuItem(func() {
				v.action()
			}, ui.Text(v.title)))
		}

		m := ui.Menu(ui.TertiaryButton(nil).Title("...").AccessibilityLabel(StrShowMoreFolders.Get(wnd)), ui.MenuGroup(items...))
		result = append(result, m)

		if len(tmp) > 0 {
			result = append(result, tmp[len(tmp)-1].view)
		}

	} else {
		for _, v := range tmp {
			result = append(result, v.view)
		}
	}

	return breadcrumb.Breadcrumbs(result...)
}

var StrShowMoreFolders = i18n.MustString("nago.drive.breadcrumbs.triplepoints",
	i18n.Values{
		language.English: "Show more folders",
		language.German:  "Mehr Ordner anzeigen",
	},
)

func dialogCreateDirectory(wnd core.Window, presented *core.State[bool], onCreate func(name string) error) core.View {
	if !presented.Get() {
		return nil
	}

	text := core.DerivedState[string](presented, "dir-name")
	return alert.Dialog(
		StrDialogCreateDirTitle.Get(wnd),
		ui.TextField(StrName.Get(wnd), text.Get()).InputValue(text).SupportingText(StrDialogEnterDirName.Get(wnd)),
		presented,
		alert.Closeable(),
		alert.Cancel(nil),
		alert.Create(func() (close bool) {
			if err := onCreate(text.Get()); err != nil {
				alert.ShowBannerError(wnd, err)
				return false
			}

			return true
		}),
	)
}

func (c TDrive) calculateBreadcrumbs(virtualRoot drive.FID, fid drive.FID) ([]drive.FID, error) {
	var res []drive.FID
	for fid != "" {
		optFile, err := c.stat(fid)
		if err != nil {
			return nil, err
		}

		if optFile.IsNone() {
			return res, nil
		}

		res = append(res, fid)

		if fid == virtualRoot {
			break
		}

		fid = optFile.Unwrap().Parent
	}

	slices.Reverse(res)
	return res, nil
}

func dialogRename(wnd core.Window, presented *core.State[bool], stat drive.Stat, rename drive.Rename, optFid *core.State[drive.FID]) core.View {
	if !presented.Get() || optFid.Get() == "" {
		return nil
	}

	fid := optFid.Get()

	optFile, err := stat(wnd.Subject(), fid)
	if err != nil {
		alert.ShowBannerError(wnd, err)
		return nil
	}

	if optFile.IsNone() {
		alert.ShowBannerError(wnd, fmt.Errorf("file not found: %s: %w", fid, os.ErrNotExist))
		return nil
	}

	file := optFile.Unwrap()
	newName := core.AutoState[string](wnd).Init(func() string {
		return file.Name()
	})

	errState := core.AutoState[string](wnd)

	return alert.Dialog(
		StrDialogRenameTitle.Get(wnd),
		ui.TextField(rstring.LabelName.Get(wnd), newName.Get()).InputValue(newName).SupportingText(StrDialogRenameDesc.Get(wnd)).ErrorText(errState.Get()),
		presented,
		alert.Closeable(),
		alert.Cancel(nil),
		alert.Larger(),
		alert.Save(func() (close bool) {
			errState.Set("")
			if err := rename(wnd.Subject(), fid, newName.Get()); err != nil {
				if errors.Is(err, os.ErrInvalid) {
					errState.Set(StrDialogRenameInvalidName.Get(wnd))
					return
				}

				alert.ShowBannerError(wnd, err)
				return
			}

			return true
		}),
	)
}
