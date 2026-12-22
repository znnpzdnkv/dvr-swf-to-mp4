// Package processor ties the stages together: indexing .swf files → grouping by date →
// chronological joining into one MP4 per day.
package processor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/muxer"
	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/parser"
)

// LogFileName is the run log saved into the output folder
// (handy to attach to a bug report).
const LogFileName = "DVR-Stream-Rescue_log.txt"

// Options are the processing parameters.
type Options struct {
	Files     []string       // source .swf files
	OutputDir string         // where to save the result
	Location  *time.Location // time zone used to split by date
	TZLabel   string         // time zone name for the log
}

// Reporter receives progress. Methods are called from the worker goroutine.
type Reporter interface {
	Progress(step int, fraction float64, text string)
	Log(msg string)
}

// OutputFile is one finished video.
type OutputFile struct {
	Path      string
	Day       string
	Fragments int
	Duration  time.Duration
	Size      int64
}

// Result is the outcome of a run.
type Result struct {
	Outputs []OutputFile
}

type group struct {
	day    int32
	ps     int32
	stream int // stream number (1..N) if several streams were found on that day, else 0
	gops   []parser.GOPIndex
	bytes  int64
	secs   float64
}

// Run performs the whole job. Cancel through ctx.
func Run(ctx context.Context, opt Options, rep Reporter) (*Result, error) {
	if opt.Location == nil {
		opt.Location = time.UTC
	}
	if err := os.MkdirAll(opt.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf(i18n.T("err.mkout"), err)
	}
	lg := newLogger(rep, filepath.Join(opt.OutputDir, LogFileName))
	defer lg.close()
	pr := &throttle{rep: rep}

	lg.log(i18n.T("log.start", time.Now().Format("2006-01-02 15:04:05")))
	lg.log(i18n.T("log.inputs", len(opt.Files), opt.OutputDir))
	lg.log(i18n.T("log.tz", opt.TZLabel))

	// ---------- Step 1: indexing ----------
	reg := parser.NewParamRegistry()
	all, err := indexAll(ctx, opt, reg, lg, pr)
	if err != nil {
		return nil, cancelled(lg, err)
	}
	if len(all) == 0 {
		lg.log(i18n.T("log.novideo"))
		return nil, errors.New(i18n.T("err.novideo"))
	}

	// ---------- Grouping by date ----------
	groups, dups := groupByDay(all, opt.Location)
	all = nil // the memory now belongs to the groups
	lg.log("")
	lg.log(i18n.T("log.days", countDays(groups)))
	for _, g := range groups {
		lg.log(i18n.T("log.day", FormatDay(g.day), streamLabel(g, reg), len(g.gops), FormatDuration(time.Duration(g.secs*float64(time.Second)))))
	}
	if dups > 0 {
		lg.log(i18n.T("log.dups", dups))
	}
	if hasStreams(groups) {
		lg.log(i18n.T("log.streams1"))
		lg.log(i18n.T("log.streams2"))
	}

	// ---------- Step 2: muxing ----------
	res, err := muxAll(ctx, opt, reg, groups, lg, pr)
	if err != nil {
		return res, cancelled(lg, err)
	}
	pr.force(2, 1, i18n.T("status.done"))
	lg.log("")
	lg.log(i18n.T("log.done", len(res.Outputs), opt.OutputDir))
	return res, nil
}

func cancelled(lg *logger, err error) error {
	if errors.Is(err, context.Canceled) {
		lg.log(i18n.T("log.cancelled"))
	} else {
		lg.log(i18n.T("log.error", err))
	}
	return err
}

func indexAll(ctx context.Context, opt Options, reg *parser.ParamRegistry, lg *logger, pr *throttle) ([]parser.GOPIndex, error) {
	sizes := make([]int64, len(opt.Files))
	var total int64
	for i, p := range opt.Files {
		if fi, err := os.Stat(p); err == nil {
			sizes[i] = fi.Size()
			total += fi.Size()
		}
	}
	lg.log("")
	lg.log(i18n.T("log.step1", FormatBytes(total)))

	var all []parser.GOPIndex
	var done int64
	n := len(opt.Files)
	for i, path := range opt.Files {
		text := i18n.T("status.scan", i+1, n)
		pr.force(1, frac(done, total), text)
		gops, st, err := parser.IndexFile(ctx, path, int32(i), reg, func(pos int64) {
			pr.update(1, frac(done+pos, total), text)
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		done += sizes[i]
		all = append(all, gops...)

		name := filepath.Base(path)
		if st.Size == 0 && err != nil {
			lg.log(i18n.T("log.openfail", i+1, n, name, err))
			continue
		}
		if len(gops) == 0 {
			lg.log(i18n.T("log.novid", i+1, n, name, FormatBytes(st.Size)))
		} else {
			lg.log(i18n.T("log.file", i+1, n, name, FormatBytes(st.Size), st.GOPs,
				formatTS(st.MinTS, opt.Location), formatTS(st.MaxTS, opt.Location)))
		}
		if err != nil {
			lg.log(i18n.T("log.readerr", err))
		}
		if st.SkippedBytes > 0 && st.SkippedBytes*100 >= st.Size { // more than 1% of the file
			lg.log(i18n.T("log.skipped", FormatBytes(st.SkippedBytes)))
		}
		if st.NoParamsGOPs > 0 {
			lg.log(i18n.T("log.noparams", st.NoParamsGOPs))
		}
		if st.OrphanP > 0 {
			lg.log(i18n.T("log.orphan", st.OrphanP))
		}
	}
	pr.force(1, 1, i18n.T("status.scan", n, n))
	return all, nil
}

// groupByDay splits blocks by day (and by stream within a day), sorts them
// by time and removes duplicates. It returns the groups and the duplicate count.
func groupByDay(all []parser.GOPIndex, loc *time.Location) ([]*group, int) {
	for i := range all {
		t := time.Unix(int64(all[i].Timestamp), 0).In(loc)
		y, m, d := t.Date()
		all[i].Day = int32(y*10000 + int(m)*100 + d)
	}
	sort.Slice(all, func(a, b int) bool {
		x, y := &all[a], &all[b]
		if x.Day != y.Day {
			return x.Day < y.Day
		}
		if x.ParamSet != y.ParamSet {
			return x.ParamSet < y.ParamSet
		}
		if x.Timestamp != y.Timestamp {
			return x.Timestamp < y.Timestamp
		}
		if x.FileID != y.FileID {
			return x.FileID < y.FileID
		}
		return x.Start < y.Start
	})

	var groups []*group
	dups := 0
	type dupKey struct {
		frames, data uint32
	}
	seen := map[dupKey]struct{}{}
	var lastTS uint32
	for i := range all {
		g := &all[i]
		var cur *group
		if n := len(groups); n > 0 && groups[n-1].day == g.Day && groups[n-1].ps == g.ParamSet {
			cur = groups[n-1]
		} else {
			cur = &group{day: g.Day, ps: g.ParamSet}
			groups = append(groups, cur)
			clear(seen)
		}
		// The same fragment present in several files (overlapping exports) is joined
		// only once. We compare the time, the frame count and the amount of pure
		// H.264 data: junk and audio between frames may differ between files.
		if g.Timestamp != lastTS {
			clear(seen)
			lastTS = g.Timestamp
		}
		k := dupKey{g.Frames, g.DataBytes}
		if _, ok := seen[k]; ok {
			dups++
			continue
		}
		seen[k] = struct{}{}
		cur.gops = append(cur.gops, *g)
		cur.bytes += g.Size()
		cur.secs += g.Duration()
	}

	// Number the streams within a day (if there are several).
	for i := 0; i < len(groups); {
		j := i
		for j < len(groups) && groups[j].day == groups[i].day {
			j++
		}
		if j-i > 1 {
			for k := i; k < j; k++ {
				groups[k].stream = k - i + 1
			}
		}
		i = j
	}
	return groups, dups
}

func muxAll(ctx context.Context, opt Options, reg *parser.ParamRegistry, groups []*group, lg *logger, pr *throttle) (*Result, error) {
	res := &Result{}
	var total, done int64
	for _, g := range groups {
		total += g.bytes
	}
	lg.log("")
	lg.log(i18n.T("log.step2"))

	files := newFileCache(opt.Files, 16)
	defer files.closeAll()
	sc := parser.NewScanner(nil, 0, 0)
	var buf []byte
	readWarnings := 0

	for gi, g := range groups {
		day := FormatDay(g.day)
		dayDir := filepath.Join(opt.OutputDir, day)
		if err := os.MkdirAll(dayDir, 0o755); err != nil {
			return res, fmt.Errorf(i18n.T("err.mkday"), dayDir, err)
		}
		base := day
		if g.stream > 0 {
			base = i18n.T("stream.file", day, g.stream)
		}
		outPath := uniquePath(dayDir, base, ".mp4")
		text := i18n.T("status.mux", day, streamLabel(g, reg), gi+1, len(groups))
		pr.force(2, frac(done, total), text)

		w, err := muxer.Create(outPath, reg.Get(g.ps), time.Unix(int64(g.gops[0].Timestamp), 0))
		if err != nil {
			return res, explainWriteError(err)
		}
		written := 0
		for i := range g.gops {
			gop := &g.gops[i]
			if err := ctx.Err(); err != nil {
				w.Abort()
				return res, err
			}
			f, err := files.get(gop.FileID)
			if err != nil {
				w.Abort()
				return res, fmt.Errorf(i18n.T("err.opensrc"), err)
			}
			w.BeginGOP()
			delta := muxer.FrameDuration(gop.FPS)
			var werr error
			buf, err = parser.ReadGOP(sc, f, gop, buf, func(fr parser.Frame) error {
				if werr = w.WriteFrame(fr.Data, fr.Key, delta); werr != nil {
					return werr
				}
				return nil
			})
			if werr != nil {
				w.Abort()
				return res, explainWriteError(werr)
			}
			if err != nil {
				readWarnings++
				if readWarnings <= 20 {
					lg.log(i18n.T("log.partial", filepath.Base(opt.Files[gop.FileID]), gop.Start, err))
				}
			} else {
				written++
			}
			done += gop.Size()
			pr.update(2, frac(done, total), text)
		}
		samples, dur, size := w.Samples(), w.Duration(), w.Size()
		if err := w.Finish(); err != nil {
			if errors.Is(err, muxer.ErrEmpty) {
				lg.log(i18n.T("log.noframes", day, streamLabel(g, reg)))
				continue
			}
			return res, explainWriteError(err)
		}
		res.Outputs = append(res.Outputs, OutputFile{Path: outPath, Day: day, Fragments: written, Duration: dur, Size: size})
		lg.log(i18n.T("log.joined",
			day, streamLabel(g, reg), written, samples, FormatClock(dur), FormatBytes(size)))
		lg.log(i18n.T("log.outfile", outPath))
	}
	if readWarnings > 20 {
		lg.log(i18n.T("log.warnings", readWarnings))
	}
	return res, nil
}

// uniquePath picks a name without overwriting existing files:
// base.mp4, base_1.mp4, base_2.mp4, ...
func uniquePath(dir, base, ext string) string {
	p := filepath.Join(dir, base+ext)
	for i := 1; exists(p) || exists(p+".part"); i++ {
		p = filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, i, ext))
	}
	return p
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func streamLabel(g *group, reg *parser.ParamRegistry) string {
	if g.stream == 0 {
		return ""
	}
	ps := reg.Get(g.ps)
	return i18n.T("stream.suffix", g.stream, ps.Width, ps.Height)
}

func hasStreams(groups []*group) bool {
	for _, g := range groups {
		if g.stream > 0 {
			return true
		}
	}
	return false
}

func countDays(groups []*group) int {
	n := 0
	for i, g := range groups {
		if i == 0 || groups[i-1].day != g.day {
			n++
		}
	}
	return n
}

func frac(done, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return min(float64(done)/float64(total), 1)
}

// ---------- cache of open source files ----------

// fileCache keeps a limited number of source files open: the blocks of one day come
// interleaved from hundreds of files, and the default descriptor limit on macOS is 256.
type fileCache struct {
	paths []string
	max   int
	open  map[int32]*os.File
	lru   []int32
}

func newFileCache(paths []string, max int) *fileCache {
	return &fileCache{paths: paths, max: max, open: make(map[int32]*os.File)}
}

func (c *fileCache) get(id int32) (*os.File, error) {
	if f, ok := c.open[id]; ok {
		if c.lru[len(c.lru)-1] != id {
			for i, v := range c.lru {
				if v == id {
					c.lru = append(c.lru[:i], c.lru[i+1:]...)
					break
				}
			}
			c.lru = append(c.lru, id)
		}
		return f, nil
	}
	if len(c.open) >= c.max {
		old := c.lru[0]
		c.lru = c.lru[1:]
		c.open[old].Close()
		delete(c.open, old)
	}
	f, err := os.Open(c.paths[id])
	if err != nil {
		return nil, err
	}
	c.open[id] = f
	c.lru = append(c.lru, id)
	return f, nil
}

func (c *fileCache) closeAll() {
	for _, f := range c.open {
		f.Close()
	}
	clear(c.open)
	c.lru = nil
}

// ---------- log and progress ----------

type logger struct {
	rep Reporter
	f   *os.File
}

func newLogger(rep Reporter, path string) *logger {
	l := &logger{rep: rep}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		l.f = f
	}
	return l
}

func (l *logger) log(msg string) {
	if l.f != nil {
		line := msg
		if strings.TrimSpace(msg) != "" {
			line = time.Now().Format("15:04:05") + "  " + msg
		}
		fmt.Fprintln(l.f, line)
	}
	l.rep.Log(msg)
}

func (l *logger) close() {
	if l.f != nil {
		fmt.Fprintln(l.f)
		l.f.Close()
	}
}

// throttle limits how often progress is reported (about 10 times a second at most).
type throttle struct {
	rep  Reporter
	last time.Time
}

func (t *throttle) update(step int, f float64, text string) {
	if now := time.Now(); now.Sub(t.last) >= 100*time.Millisecond {
		t.last = now
		t.rep.Progress(step, f, text)
	}
}

func (t *throttle) force(step int, f float64, text string) {
	t.last = time.Now()
	t.rep.Progress(step, f, text)
}
