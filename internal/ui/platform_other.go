//go:build !darwin && !windows

package ui

import (
	"os/exec"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
)

func systemLang() i18n.Lang { return langFromEnv() }

func diskInfo(string) (uint64, string, bool) { return 0, "", false }

func openFolder(path string) error {
	return exec.Command("xdg-open", path).Start()
}
