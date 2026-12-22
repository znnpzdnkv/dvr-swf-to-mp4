package ui

import (
	"fmt"
	"time"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
)

type tzOption struct {
	label string
	loc   *time.Location
}

// Landmark cities shown next to a UTC offset, to help pick the right zone.
var tzCities = map[i18n.Lang]map[int]string{
	i18n.EN: {
		-10: "Honolulu",
		-8:  "Los Angeles",
		-5:  "New York",
		-3:  "Buenos Aires",
		0:   "London (winter)",
		1:   "Berlin, Paris",
		2:   "Kyiv, Athens",
		4:   "Dubai, Baku",
		5:   "Tashkent",
		8:   "Beijing, Singapore",
		9:   "Tokyo, Seoul",
		10:  "Sydney (winter)",
	},
	i18n.RU: {
		-10: "Гавайи",
		-8:  "Лос-Анджелес",
		-5:  "Нью-Йорк",
		-3:  "Буэнос-Айрес",
		1:   "Центральная Европа",
		2:   "Калининград, Киев",
		4:   "Самара, Баку, Дубай",
		5:   "Екатеринбург, Ташкент",
		6:   "Омск, Бишкек",
		7:   "Новосибирск, Красноярск",
		8:   "Иркутск, Пекин",
		9:   "Якутск, Токио",
		10:  "Владивосток",
		11:  "Магадан, Сахалин",
		12:  "Камчатка",
	},
}

func timezoneOptions() []tzOption {
	opts := []tzOption{
		{i18n.T("tz.original"), time.UTC},
		{localLabel(), time.Local},
	}
	cities := tzCities[i18n.Current()]
	for h := -12; h <= 14; h++ {
		if h == 0 {
			continue
		}
		name := fmt.Sprintf("UTC%+d", h)
		label := name
		if h == 3 && i18n.Current() == i18n.RU {
			label = i18n.T("tz.moscow")
		} else if c, ok := cities[h]; ok {
			label = fmt.Sprintf("%s (%s)", name, c)
		}
		opts = append(opts, tzOption{label, time.FixedZone(name, h*3600)})
	}
	return opts
}

func localLabel() string {
	_, off := time.Now().Zone()
	s := fmt.Sprintf("UTC%+d", off/3600)
	if m := off % 3600 / 60; m != 0 {
		s = fmt.Sprintf("UTC%+d:%02d", off/3600, abs(m))
	}
	return i18n.T("tz.local", s)
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
