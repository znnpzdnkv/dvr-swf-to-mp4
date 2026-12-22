package ui

import (
	"os"
	"strings"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
)

// langFromLocale maps a locale name such as "ru-RU" or "ru_RU.UTF-8" to a language.
func langFromLocale(loc string) i18n.Lang {
	if strings.HasPrefix(strings.ToLower(loc), "ru") {
		return i18n.RU
	}
	return i18n.EN
}

// langFromEnv inspects the usual POSIX locale variables.
func langFromEnv() i18n.Lang {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return langFromLocale(v)
		}
	}
	return i18n.EN
}
