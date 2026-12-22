package processor

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
)

// FormatBytes formats a size for humans: "38.4 GB".
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d %s", n, i18n.T("unit.b"))
	}
	units := []string{i18n.T("unit.kb"), i18n.T("unit.mb"), i18n.T("unit.gb"), i18n.T("unit.tb"), i18n.T("unit.pb")}
	v := float64(n) / unit
	i := 0
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// FormatDuration formats e.g. "23 h 41 min", "12 min 5 s", "7 s".
func FormatDuration(d time.Duration) string {
	s := int64(d.Round(time.Second) / time.Second)
	h, m, sec := s/3600, s/60%60, s%60
	switch {
	case h > 0:
		return i18n.T("dur.hm", h, m)
	case m > 0:
		return i18n.T("dur.ms", m, sec)
	default:
		return i18n.T("dur.s", sec)
	}
}

// FormatClock formats a duration as "23:41:10".
func FormatClock(d time.Duration) string {
	s := int64(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
}

// FormatDay turns YYYYMMDD into "YYYY-MM-DD".
func FormatDay(day int32) string {
	return fmt.Sprintf("%04d-%02d-%02d", day/10000, day/100%100, day%100)
}

func formatTS(ts uint32, loc *time.Location) string {
	return time.Unix(int64(ts), 0).In(loc).Format("2006-01-02 15:04")
}

// explainWriteError adds a plain explanation to the typical write errors.
func explainWriteError(err error) error {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return err
	}
	diskFull, tooLarge := false, false
	if runtime.GOOS == "windows" {
		switch uintptr(errno) {
		case 39, 112: // ERROR_HANDLE_DISK_FULL, ERROR_DISK_FULL
			diskFull = true
		case 223: // ERROR_FILE_TOO_LARGE
			tooLarge = true
		}
	} else {
		switch uintptr(errno) {
		case 28: // ENOSPC
			diskFull = true
		case 27: // EFBIG
			tooLarge = true
		}
	}
	switch {
	case diskFull:
		return fmt.Errorf(i18n.T("err.diskfull"), err)
	case tooLarge:
		return fmt.Errorf(i18n.T("err.toolarge"), err)
	}
	return err
}
