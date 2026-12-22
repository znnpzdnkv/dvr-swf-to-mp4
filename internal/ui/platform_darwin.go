//go:build darwin

package ui

import (
	"os/exec"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
)

// systemLang returns the language of the macOS user locale (Russian or English).
func systemLang() i18n.Lang {
	out, err := exec.Command("defaults", "read", "-g", "AppleLocale").Output()
	if err != nil {
		return langFromEnv()
	}
	return langFromLocale(strings.TrimSpace(string(out)))
}

// diskInfo returns the free space and file system type for a folder.
func diskInfo(path string) (free uint64, fsType string, ok bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, "", false
	}
	return st.Bavail * uint64(st.Bsize), unix.ByteSliceToString(st.Fstypename[:]), true
}

// openFolder opens the folder in Finder.
func openFolder(path string) error {
	return exec.Command("open", path).Start()
}
