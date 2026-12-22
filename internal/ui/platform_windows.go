//go:build windows

package ui

import (
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
)

// systemLang returns the language of the Windows user locale (Russian or English).
func systemLang() i18n.Lang {
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")
	buf := make([]uint16, 85)
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); r == 0 {
		return i18n.EN
	}
	return langFromLocale(windows.UTF16ToString(buf))
}

// diskInfo returns the free space and file system type (NTFS, exFAT, FAT32...) for a folder.
func diskInfo(path string) (free uint64, fsType string, ok bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, "", false
	}
	var avail, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &total, &totalFree); err != nil {
		return 0, "", false
	}
	if root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`); err == nil {
		buf := make([]uint16, windows.MAX_PATH+1)
		if windows.GetVolumeInformation(root, nil, 0, nil, nil, nil, &buf[0], uint32(len(buf))) == nil {
			fsType = windows.UTF16ToString(buf)
		}
	}
	return avail, fsType, true
}

// openFolder opens the folder in Explorer.
func openFolder(path string) error {
	return exec.Command("explorer.exe", filepath.Clean(path)).Start()
}
