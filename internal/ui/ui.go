// Package ui is the Fyne graphical interface: one screen with the steps
// (output folder, source files, time zone, run), a progress bar and a log.
// All file work lives in the processor package; this package only draws and reacts.
package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/ncruces/zenity"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/processor"
)

const (
	prefOutputDir = "outputDir"
	prefTimezone  = "timezone"
	prefLanguage  = "language"

	maxLogLines = 600 // kept in the window; the full log is written to a file in the output folder
)

type appUI struct {
	app fyne.App
	win fyne.Window

	// State (changed only on the Fyne main thread).
	files        []string
	totalSize    int64
	running      bool
	closing      bool
	busyPick     bool
	haveResult   bool
	cancel       context.CancelFunc
	done         chan struct{}
	lastOutput   string
	stepStart    time.Time
	etaText      string
	tzOptions    []tzOption
	progressText string // last status line, kept while the screen is rebuilt

	// Widgets.
	outEntry                                     *widget.Entry
	btnOut, btnOne, btnMany, btnFolder, btnReset *widget.Button
	filesLabel                                   *widget.Label
	tzSelect                                     *widget.Select
	langSelect                                   *widget.Select
	startBtn                                     *widget.Button
	progress                                     *widget.ProgressBar
	stepLabel                                    *widget.Label
	openBtn                                      *widget.Button
	logLabel                                     *widget.Label
	logScroll                                    *container.Scroll
	page                                         *container.Scroll

	// Log: lines arrive from any goroutine and are shown in batches.
	logMu        sync.Mutex
	logPending   []string
	logScheduled bool
	logLines     []string
}

// Run creates the window and shows the main screen.
func Run(a fyne.App, icon fyne.Resource) {
	if icon != nil {
		a.SetIcon(icon)
	}
	lang := systemLang()
	if saved := a.Preferences().String(prefLanguage); saved != "" {
		lang = i18n.Parse(saved)
	}
	i18n.Set(lang)

	u := &appUI{app: a, tzOptions: timezoneOptions()}
	u.win = a.NewWindow(i18n.T("app.name"))
	u.win.SetContent(u.build())
	u.win.Resize(fyne.NewSize(900, 820))
	u.win.CenterOnScreen()
	u.win.SetMaster()
	u.win.SetOnDropped(u.onDropped)
	u.win.SetCloseIntercept(u.onClose)
	u.log(i18n.T("log.hello"))
	u.win.ShowAndRun()
}

// ==================== screen ====================

func (u *appUI) build() fyne.CanvasObject {
	// ---- header ----
	title := widget.NewLabelWithStyle(i18n.T("app.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameHeadingText
	title.Wrapping = fyne.TextWrapWord
	subtitle := widget.NewLabel(i18n.T("app.subtitle"))
	subtitle.Wrapping = fyne.TextWrapWord
	privacy := caption(i18n.T("app.privacy"))

	langs := make([]string, len(i18n.Langs))
	for i, l := range i18n.Langs {
		langs[i] = l.Name()
	}
	u.langSelect = widget.NewSelect(langs, u.onLanguage)
	for i, l := range i18n.Langs {
		if l == i18n.Current() {
			u.langSelect.SetSelectedIndex(i)
		}
	}
	head := container.NewVBox(
		container.NewBorder(nil, nil, nil, container.NewCenter(container.NewHBox(widget.NewLabel(i18n.T("lang.label")), u.langSelect)), title),
		subtitle,
		privacy,
	)

	// ---- step 1: output folder ----
	u.outEntry = widget.NewEntry()
	u.outEntry.SetPlaceHolder(i18n.T("step1.ph"))
	u.outEntry.SetText(u.app.Preferences().String(prefOutputDir))
	u.btnOut = widget.NewButtonWithIcon(i18n.T("step1.pick"), theme.FolderOpenIcon(), u.pickOutput)
	step1 := card(
		header(i18n.T("step1.title")),
		caption(i18n.T("step1.hint")),
		container.NewBorder(nil, nil, u.btnOut, nil, u.outEntry),
	)

	// ---- step 2: source files ----
	u.btnOne = widget.NewButtonWithIcon(i18n.T("step2.one"), theme.FileIcon(), u.pickOne)
	u.btnMany = widget.NewButtonWithIcon(i18n.T("step2.many"), theme.ContentCopyIcon(), u.pickMany)
	u.btnFolder = widget.NewButtonWithIcon(i18n.T("step2.folder"), theme.FolderOpenIcon(), u.pickFolder)
	u.btnReset = widget.NewButtonWithIcon(i18n.T("step2.reset"), theme.ContentClearIcon(), u.clearFiles)
	u.filesLabel = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	u.filesLabel.Wrapping = fyne.TextWrapWord
	u.updateFilesLabel()
	step2 := card(
		header(i18n.T("step2.title")),
		container.NewBorder(nil, nil, nil, u.btnReset, container.NewGridWithColumns(3, u.btnOne, u.btnMany, u.btnFolder)),
		u.filesLabel,
	)

	// ---- step 3: time zone ----
	labels := make([]string, len(u.tzOptions))
	for i, o := range u.tzOptions {
		labels[i] = o.label
	}
	// Built by hand to get a localized placeholder (Fyne has no translation for "(Select one)").
	u.tzSelect = &widget.Select{Options: labels, PlaceHolder: i18n.T("step3.ph"), OnChanged: func(string) {
		u.app.Preferences().SetInt(prefTimezone, u.tzSelect.SelectedIndex())
	}}
	u.tzSelect.ExtendBaseWidget(u.tzSelect)
	idx := u.app.Preferences().IntWithFallback(prefTimezone, 0)
	if idx < 0 || idx >= len(labels) {
		idx = 0
	}
	u.tzSelect.SetSelectedIndex(idx)
	about := widget.NewLabel(i18n.T("step3.about"))
	about.Wrapping = fyne.TextWrapWord
	step3 := card(
		header(i18n.T("step3.title")),
		container.NewBorder(nil, nil, widget.NewLabel(i18n.T("step3.select")), nil, u.tzSelect),
		caption(i18n.T("step3.hint")),
		about,
	)

	// ---- step 4: run ----
	u.startBtn = widget.NewButtonWithIcon(i18n.T("btn.start"), theme.MediaPlayIcon(), u.onStartStop)
	u.startBtn.Importance = widget.HighImportance
	step4 := card(
		header(i18n.T("step4.title")),
		container.New(&tallLayout{height: 48}, u.startBtn),
	)

	// ---- progress ----
	u.progress = widget.NewProgressBar()
	u.progress.TextFormatter = func() string {
		s := fmt.Sprintf("%.0f%%", u.progress.Value*100)
		if u.etaText != "" {
			s += "   ·   " + u.etaText
		}
		return s
	}
	u.stepLabel = widget.NewLabel(i18n.T("progress.idle"))
	u.stepLabel.Wrapping = fyne.TextWrapWord
	u.openBtn = widget.NewButtonWithIcon(i18n.T("btn.open"), theme.FolderIcon(), u.openResult)
	u.openBtn.Importance = widget.SuccessImportance
	if !u.haveResult {
		u.openBtn.Hide()
	}
	if u.progressText != "" {
		u.stepLabel.SetText(u.progressText)
	}
	step5 := card(header(i18n.T("progress.title")), u.progress, u.stepLabel, u.openBtn)

	// ---- log ----
	u.logLabel = widget.NewLabel(strings.Join(u.logLines, "\n"))
	u.logLabel.Wrapping = fyne.TextWrapWord
	u.logLabel.Selectable = true
	u.logScroll = container.NewVScroll(u.logLabel)
	u.logScroll.SetMinSize(fyne.NewSize(0, 220))
	logCard := card(header(i18n.T("log.title")), u.logScroll)

	u.page = container.NewVScroll(container.NewPadded(container.NewVBox(head, step1, step2, step3, step4, step5, logCard)))
	return u.page
}

// onLanguage switches the interface language and rebuilds the screen.
func (u *appUI) onLanguage(name string) {
	var lang i18n.Lang
	for _, l := range i18n.Langs {
		if l.Name() == name {
			lang = l
		}
	}
	if lang == "" || lang == i18n.Current() || u.running {
		return
	}
	i18n.Set(lang)
	u.app.Preferences().SetString(prefLanguage, string(lang))
	u.tzOptions = timezoneOptions()
	u.progressText = ""
	u.win.SetTitle(i18n.T("app.name"))
	u.win.SetContent(u.build())
}

// card is a padded block with a border.
func card(objs ...fyne.CanvasObject) fyne.CanvasObject {
	return widget.NewCard("", "", container.NewVBox(objs...))
}

// header is a bold block title that wraps.
func header(text string) *widget.Label {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.SizeName = theme.SizeNameSubHeadingText
	l.Wrapping = fyne.TextWrapWord
	return l
}

func caption(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	l.SizeName = theme.SizeNameCaptionText
	return l
}

// ---------- choosing folders and files ----------

// pickAsync opens the system chooser in the background (it blocks) and hands the
// result back to the main thread.
func (u *appUI) pickAsync(pick func(parent []zenity.Option) ([]string, error), onOK func([]string), fallback func()) {
	if u.busyPick || u.running {
		return
	}
	u.busyPick = true
	parent := nativeParent(u.win)
	go func() {
		paths, err := pick(parent)
		fyne.Do(func() {
			u.busyPick = false
			switch {
			case err == nil:
				onOK(paths)
			case errors.Is(err, errCanceled):
			default:
				fallback()
			}
		})
	}()
}

func (u *appUI) pickOne() {
	u.pickAsync(selectFileNative, u.addPaths, u.fallbackOpenFile)
}

func (u *appUI) pickMany() {
	u.pickAsync(selectFilesNative, u.addPaths, u.fallbackOpenFile)
}

func (u *appUI) pickFolder() {
	u.pickAsync(func(p []zenity.Option) ([]string, error) {
		dir, err := selectFolderNative(p, i18n.T("pick.folder"), "")
		return []string{dir}, err
	}, u.addPaths, func() {
		u.fallbackOpenFolder(func(dir string) { u.addPaths([]string{dir}) })
	})
}

func (u *appUI) pickOutput() {
	current := u.outEntry.Text
	u.pickAsync(func(p []zenity.Option) ([]string, error) {
		dir, err := selectFolderNative(p, i18n.T("pick.out"), current)
		return []string{dir}, err
	}, func(d []string) { u.setOutput(d[0]) }, func() { u.fallbackOpenFolder(u.setOutput) })
}

func (u *appUI) setOutput(dir string) {
	u.outEntry.SetText(dir)
	u.app.Preferences().SetString(prefOutputDir, dir)
}

func (u *appUI) onDropped(_ fyne.Position, uris []fyne.URI) {
	if u.running {
		return
	}
	var paths []string
	for _, uri := range uris {
		if uri.Scheme() == "file" {
			paths = append(paths, uri.Path())
		}
	}
	if len(paths) > 0 {
		u.addPaths(paths)
	}
}

// addPaths adds files/folders to the list. Folders are scanned in the background.
func (u *appUI) addPaths(paths []string) {
	u.setInputsEnabled(false)
	u.filesLabel.SetText(i18n.T("step2.scanning"))
	existing := append([]string(nil), u.files...)
	go func() {
		found, err := processor.CollectSWF(paths)
		merged := existing
		seen := make(map[string]bool, len(existing))
		for _, f := range existing {
			seen[f] = true
		}
		added := 0
		for _, f := range found {
			if !seen[f] {
				seen[f] = true
				merged = append(merged, f)
				added++
			}
		}
		total := processor.TotalSize(merged)
		fyne.Do(func() {
			u.setInputsEnabled(true)
			u.files, u.totalSize = merged, total
			u.updateFilesLabel()
			switch {
			case err != nil:
				u.showMessage(i18n.T("dlg.unreadable"), err.Error())
			case len(found) == 0:
				u.showMessage(i18n.T("dlg.empty"), i18n.T("dlg.emptytext"))
			default:
				u.log(i18n.T("log.added", added, len(merged), processor.FormatBytes(total)))
			}
		})
	}()
}

func (u *appUI) clearFiles() {
	if u.running {
		return
	}
	u.files, u.totalSize = nil, 0
	u.updateFilesLabel()
}

func (u *appUI) updateFilesLabel() {
	if len(u.files) == 0 {
		u.filesLabel.SetText(i18n.T("step2.empty"))
		return
	}
	u.filesLabel.SetText(i18n.T("step2.count", len(u.files), processor.FormatBytes(u.totalSize)))
}

func (u *appUI) setInputsEnabled(on bool) {
	for _, w := range []fyne.Disableable{u.btnOut, u.outEntry, u.btnOne, u.btnMany, u.btnFolder, u.btnReset, u.tzSelect, u.langSelect} {
		if on {
			w.Enable()
		} else {
			w.Disable()
		}
	}
}

// ---------- starting ----------

func (u *appUI) onStartStop() {
	if u.running {
		if u.cancel != nil {
			u.cancel()
			u.startBtn.SetText(i18n.T("btn.stopping"))
			u.startBtn.Disable()
		}
		return
	}
	u.prepareStart()
}

func (u *appUI) prepareStart() {
	out := strings.TrimSpace(u.outEntry.Text)
	if out == "" {
		u.showMessage(i18n.T("dlg.noout"), i18n.T("dlg.nooutText"))
		return
	}
	if len(u.files) == 0 {
		u.showMessage(i18n.T("dlg.nofiles"), i18n.T("dlg.nofilesTxt"))
		return
	}
	if abs, err := filepath.Abs(out); err == nil {
		out = abs
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		u.showMessage(i18n.T("dlg.mkfail"), i18n.T("dlg.mkfailTxt", err))
		return
	}
	u.setOutput(out)

	// Warn about free space and FAT32 (it cannot hold files over 4 GB).
	var warnings []string
	if free, fsType, ok := diskInfo(out); ok {
		if free < uint64(u.totalSize) {
			warnings = append(warnings, i18n.T("warn.space", processor.FormatBytes(int64(free)), processor.FormatBytes(u.totalSize)))
		}
		if isFAT(fsType) {
			warnings = append(warnings, i18n.T("warn.fat"))
		}
	}
	if len(warnings) > 0 {
		msg := widget.NewLabel(strings.Join(warnings, "\n\n") + "\n\n" + i18n.T("warn.ask"))
		msg.Wrapping = fyne.TextWrapWord
		d := dialog.NewCustomConfirm(i18n.T("dlg.warn"), i18n.T("dlg.warnGo"), i18n.T("dlg.warnBack"), msg, func(ok bool) {
			if ok {
				u.launch(out)
			}
		}, u.win)
		d.Resize(fyne.NewSize(520, 0))
		d.Show()
		return
	}
	u.launch(out)
}

func (u *appUI) launch(out string) {
	tz := u.tzOptions[max(u.tzSelect.SelectedIndex(), 0)]
	opts := processor.Options{
		Files:     append([]string(nil), u.files...),
		OutputDir: out,
		Location:  tz.loc,
		TZLabel:   tz.label,
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	u.done = make(chan struct{})
	u.running = true
	u.haveResult = false
	u.lastOutput = out
	u.stepStart = time.Now()
	u.etaText = ""
	u.progress.SetValue(0)
	u.stepLabel.SetText(i18n.T("progress.init"))
	u.setRunningUI(true)
	u.page.ScrollToBottom()
	u.log(i18n.T("log.go"))

	done := u.done
	go func() {
		defer close(done)
		res, err := processor.Run(ctx, opts, &reporter{u: u})
		cancel()
		fyne.Do(func() { u.finished(res, err) })
	}()
}

func (u *appUI) finished(res *processor.Result, err error) {
	u.running = false
	u.cancel = nil
	u.etaText = ""
	u.setRunningUI(false)
	n := 0
	if res != nil {
		n = len(res.Outputs)
	}
	if n > 0 {
		u.haveResult = true
		u.openBtn.Show()
	}
	if u.closing {
		return
	}
	switch {
	case err == nil:
		u.progress.SetValue(1)
		u.setStatus(i18n.T("run.done", n))
		u.log(i18n.T("run.done", n))
		u.showMessage(i18n.T("dlg.done"), i18n.T("dlg.donetext", n))
	case errors.Is(err, context.Canceled):
		u.setStatus(i18n.T("run.stopped", n))
		u.log(i18n.T("log.stopped"))
	default:
		u.setStatus(i18n.T("run.failed"))
		u.log(i18n.T("log.error", err))
		u.showMessage(i18n.T("dlg.error"), i18n.T("dlg.errtext", err, processor.LogFileName))
	}
}

func (u *appUI) setStatus(text string) {
	u.progressText = text
	u.stepLabel.SetText(text)
}

func (u *appUI) setRunningUI(running bool) {
	u.setInputsEnabled(!running)
	if running {
		u.openBtn.Hide()
		u.startBtn.Enable()
		u.startBtn.SetText(i18n.T("btn.stop"))
		u.startBtn.SetIcon(theme.MediaStopIcon())
		u.startBtn.Importance = widget.DangerImportance
	} else {
		u.startBtn.Enable()
		u.startBtn.SetText(i18n.T("btn.start"))
		u.startBtn.SetIcon(theme.MediaPlayIcon())
		u.startBtn.Importance = widget.HighImportance
	}
	u.startBtn.Refresh()
}

func (u *appUI) openResult() {
	if u.lastOutput == "" {
		return
	}
	if err := openFolder(u.lastOutput); err != nil {
		u.showMessage(i18n.T("dlg.openfail"), i18n.T("dlg.openfailTx", err, u.lastOutput))
	}
}

func (u *appUI) onClose() {
	if !u.running {
		u.win.Close()
		return
	}
	msg := widget.NewLabel(i18n.T("dlg.closeText"))
	msg.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(i18n.T("dlg.closeTitle"), i18n.T("btn.stopclose"), i18n.T("btn.keep"), msg, func(ok bool) {
		if !ok || !u.running {
			return
		}
		u.closing = true
		u.cancel()
		done := u.done
		go func() {
			select {
			case <-done:
			case <-time.After(15 * time.Second):
			}
			fyne.Do(u.win.Close)
		}()
	}, u.win)
	d.Resize(fyne.NewSize(460, 0))
	d.Show()
}

func (u *appUI) showMessage(title, text string) {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustom(title, i18n.T("btn.ok"), l, u.win)
	d.Resize(fyne.NewSize(480, 0))
	d.Show()
}

// ---------- log and progress ----------

// log may be called from any goroutine: lines are shown in batches every 150 ms
// so that hundreds of messages in a row do not freeze the interface.
func (u *appUI) log(msg string) {
	u.logMu.Lock()
	u.logPending = append(u.logPending, msg)
	if !u.logScheduled {
		u.logScheduled = true
		time.AfterFunc(150*time.Millisecond, u.flushLog)
	}
	u.logMu.Unlock()
}

func (u *appUI) flushLog() {
	u.logMu.Lock()
	pending := u.logPending
	u.logPending = nil
	u.logScheduled = false
	u.logMu.Unlock()
	fyne.Do(func() {
		u.logLines = append(u.logLines, pending...)
		if extra := len(u.logLines) - maxLogLines; extra > 0 {
			u.logLines = append([]string{i18n.T("log.head", processor.LogFileName)}, u.logLines[extra+1:]...)
		}
		u.logLabel.SetText(strings.Join(u.logLines, "\n"))
		u.logScroll.ScrollToBottom()
	})
}

type reporter struct{ u *appUI }

func (r *reporter) Log(msg string) { r.u.log(msg) }

// Progress reports overall progress across both steps. Scanning only reads the
// files while joining reads and writes, so step 1 is a third of the bar and
// step 2 the remaining two thirds.
func (r *reporter) Progress(step int, f float64, text string) {
	overall := f / 3
	if step == 2 {
		overall = 1.0/3 + f*2/3
	}
	fyne.Do(func() {
		u := r.u
		if !u.running {
			return
		}
		u.etaText = eta(time.Since(u.stepStart), overall)
		u.progress.SetValue(overall)
		u.setStatus(text)
	})
}

func eta(elapsed time.Duration, f float64) string {
	if f < 0.02 || elapsed < 5*time.Second || f >= 1 {
		return ""
	}
	left := time.Duration(float64(elapsed) * (1 - f) / f)
	switch {
	case left < time.Minute:
		return i18n.T("eta.lt1")
	case left < time.Hour:
		return i18n.T("eta.min", int(left.Minutes()+0.5))
	default:
		return i18n.T("eta.hmin", int(left.Hours()), int(left.Minutes())%60)
	}
}

// ---------- helpers ----------

func isFAT(fsType string) bool {
	switch strings.ToLower(fsType) {
	case "fat", "fat12", "fat16", "fat32", "vfat", "msdos":
		return true
	}
	return false
}

// tallLayout stretches its item to the full width and gives it a minimum height (big buttons).
type tallLayout struct{ height float32 }

func (l *tallLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	s := objs[0].MinSize()
	s.Height = max(s.Height, l.height)
	return s
}

func (l *tallLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}
