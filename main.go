// DVR Stream Rescue recovers video from the proprietary .swf archives of DVRs
// (HiSilicon / Dahua / XM, H.264), sorts it by recording date and joins each
// day into a regular MP4 file.
package main

import (
	_ "embed"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/ui"
)

//go:embed Icon.png
var iconPNG []byte

func main() {
	a := app.NewWithID("io.github.znnpzdnkv.dvr-stream-rescue")
	ui.Run(a, fyne.NewStaticResource("Icon.png", iconPNG))
}
