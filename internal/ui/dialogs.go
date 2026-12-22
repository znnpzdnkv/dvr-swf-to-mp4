package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/storage"
	"github.com/ncruces/zenity"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
)

// The system file choosers (Explorer on Windows, Finder on macOS) are more familiar
// to non-technical users and can select several files at once. On Windows they are
// called through the Win32 API, on macOS through the built-in AppleScript; nothing
// has to be installed. If the system dialog is unavailable, Fyne's own dialog is used.

var errCanceled = zenity.ErrCanceled

// nativeParent attaches the system dialog to the program window (on Windows) so it
// opens on top of it. Call from the main thread.
func nativeParent(w fyne.Window) []zenity.Option {
	var hwnd uintptr
	if nw, ok := w.(driver.NativeWindow); ok {
		nw.RunNative(func(ctx any) {
			if c, ok := ctx.(driver.WindowsWindowContext); ok {
				hwnd = c.HWND
			}
		})
	}
	if hwnd != 0 {
		return []zenity.Option{zenity.Attach(hwnd), zenity.Modal()}
	}
	return nil
}

func swfFilter() zenity.Option {
	return zenity.FileFilters{{Name: i18n.T("pick.filter"), Patterns: []string{"*.swf"}, CaseFold: true}}
}

func selectFileNative(parent []zenity.Option) ([]string, error) {
	opts := append([]zenity.Option{zenity.Title(i18n.T("pick.one")), swfFilter()}, parent...)
	path, err := zenity.SelectFile(opts...)
	if err == nil && path == "" {
		return nil, errCanceled
	}
	return []string{path}, err
}

func selectFilesNative(parent []zenity.Option) ([]string, error) {
	opts := append([]zenity.Option{
		zenity.Title(i18n.T("pick.many")),
		swfFilter(),
	}, parent...)
	paths, err := zenity.SelectFileMultiple(opts...)
	if err == nil && len(paths) == 0 {
		return nil, errCanceled
	}
	return paths, err
}

func selectFolderNative(parent []zenity.Option, title, start string) (string, error) {
	opts := append([]zenity.Option{zenity.Title(title), zenity.Directory()}, parent...)
	if start != "" {
		opts = append(opts, zenity.Filename(start))
	}
	dir, err := zenity.SelectFile(opts...)
	if err == nil && dir == "" {
		return "", errCanceled
	}
	return dir, err
}

// fallbackOpenFile is Fyne's built-in dialog (single file).
func (u *appUI) fallbackOpenFile() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		path := r.URI().Path()
		r.Close()
		u.addPaths([]string{path})
	}, u.win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".swf", ".SWF"}))
	d.Resize(fyne.NewSize(760, 520))
	d.Show()
}

// fallbackOpenFolder is Fyne's built-in folder dialog.
func (u *appUI) fallbackOpenFolder(onPick func(string)) {
	d := dialog.NewFolderOpen(func(l fyne.ListableURI, err error) {
		if err != nil || l == nil {
			return
		}
		onPick(l.Path())
	}, u.win)
	d.Resize(fyne.NewSize(760, 520))
	d.Show()
}
