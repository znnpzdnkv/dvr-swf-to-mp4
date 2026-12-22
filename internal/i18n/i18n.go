// Package i18n holds the user-facing strings of the application in English and Russian.
//
// Messages are looked up by key; T falls back to English and then to the key itself,
// so a missing translation never breaks the UI.
package i18n

import (
	"fmt"
	"sync/atomic"
)

// Lang is a language code.
type Lang string

const (
	EN Lang = "en"
	RU Lang = "ru"
)

// Langs lists the supported languages in display order.
var Langs = []Lang{EN, RU}

// Name returns the language's own name, for the language picker.
func (l Lang) Name() string {
	switch l {
	case RU:
		return "Русский"
	default:
		return "English"
	}
}

var current atomic.Value // Lang

func init() { current.Store(EN) }

// Set switches the active language. Unknown codes select English.
func Set(l Lang) {
	if _, ok := catalog[l]; !ok {
		l = EN
	}
	current.Store(l)
}

// Current returns the active language.
func Current() Lang { return current.Load().(Lang) }

// Parse converts a stored code ("en", "ru") to a Lang, defaulting to English.
func Parse(s string) Lang {
	if _, ok := catalog[Lang(s)]; ok {
		return Lang(s)
	}
	return EN
}

// T returns the message for key in the active language, formatted with args.
func T(key string, args ...any) string {
	msg, ok := catalog[Current()][key]
	if !ok {
		if msg, ok = catalog[EN][key]; !ok {
			msg = key
		}
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

var catalog = map[Lang]map[string]string{EN: en, RU: ru}
