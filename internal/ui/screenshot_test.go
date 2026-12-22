package ui

import (
	"image/png"
	"os"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
)

// TestShot renders the screen to a PNG without starting any graphics, for README
// screenshots and layout checks. Fake paths and numbers only — never real footage.
//
//	DVR_SHOT=main.png [DVR_SHOT_LANG=ru] [DVR_SHOT_RUNNING=1] go test ./internal/ui -run TestShot
func TestShot(t *testing.T) {
	out := os.Getenv("DVR_SHOT")
	if out == "" {
		t.Skip()
	}
	if l := os.Getenv("DVR_SHOT_LANG"); l != "" {
		i18n.Set(i18n.Parse(l))
		defer i18n.Set(i18n.EN)
	}
	a := test.NewTempApp(t)
	u := &appUI{app: a, tzOptions: timezoneOptions()}
	u.win = test.NewTempWindow(t, nil)
	u.win.SetContent(u.build())
	u.files = []string{"a", "b"}
	u.totalSize = 26306674278
	u.updateFilesLabel()
	u.outEntry.SetText(`D:\Recovered video`)
	u.logLabel.SetText(i18n.T("log.hello"))
	if os.Getenv("DVR_SHOT_RUNNING") != "" {
		u.running = true
		u.setRunningUI(true)
		u.progress.SetValue(0.46)
		u.etaText = i18n.T("eta.min", 7)
		u.progress.Refresh()
		u.stepLabel.SetText(i18n.T("status.mux", "2026-07-29", "", 3, 12))
		u.logLabel.SetText(i18n.T("log.go") + "\n" +
			i18n.T("log.file", 1, 3, "file1.swf", "2.4 MB", 60, "2026-07-29 08:00", "2026-07-30 10:00") + "\n" +
			i18n.T("log.joined", "2026-07-29", "", 90, 1350, "00:01:18", "9.1 MB"))
	}
	u.win.Resize(fyne.NewSize(900, 1500))
	img := u.win.Canvas().Capture()
	f, _ := os.Create(out)
	defer f.Close()
	png.Encode(f, img)
}
