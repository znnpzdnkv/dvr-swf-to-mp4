package processor

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/i18n"
	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/parser"
)

// A real H.264 SPS/PPS pair (Main, 320×240).
var (
	testSPS = []byte{0x67, 0x4D, 0x40, 0x0C, 0xDA, 0x05, 0x07, 0xEC, 0x04, 0x40, 0x00, 0x00, 0x03, 0x00, 0x40, 0x00, 0x00, 0x07, 0x83, 0xC5, 0x0A, 0xA8}
	testPPS = []byte{0x68, 0xEF, 0x0F, 0xC8}
)

func annexB(nals ...[]byte) []byte {
	var b bytes.Buffer
	for _, nal := range nals {
		b.Write([]byte{0, 0, 0, 1})
		b.Write(nal)
	}
	return b.Bytes()
}

func gop(ts uint32, frames int) []byte {
	var b bytes.Buffer
	i := annexB(testSPS, testPPS, append([]byte{0x65}, bytes.Repeat([]byte{0xAB}, 64)...))
	h := make([]byte, 16)
	copy(h, []byte{0, 0, 1, parser.SigIFrame, 0x02, 15, 0, 0})
	binary.LittleEndian.PutUint32(h[8:], ts)
	binary.LittleEndian.PutUint32(h[12:], uint32(len(i)))
	b.Write(h)
	b.Write(i)
	for f := 0; f < frames; f++ {
		p := annexB(append([]byte{0x41}, bytes.Repeat([]byte{0xCD}, 32)...))
		ph := make([]byte, 8)
		copy(ph, []byte{0, 0, 1, parser.SigPFrame})
		binary.LittleEndian.PutUint32(ph[4:], uint32(len(p)))
		b.Write(ph)
		b.Write(p)
	}
	return b.Bytes()
}

type capture struct {
	logs []string
}

func (c *capture) Progress(int, float64, string) {}
func (c *capture) Log(msg string)                { c.logs = append(c.logs, msg) }

// Run the whole pipeline on a synthetic archive in both languages: the result
// must be one MP4 for the day and the log must contain no format errors.
func TestRunEndToEnd(t *testing.T) {
	for _, lang := range i18n.Langs {
		i18n.Set(lang)
		dir := t.TempDir()
		src := filepath.Join(dir, "archive.swf")
		var data bytes.Buffer
		data.Write(bytes.Repeat([]byte{0x11}, 100)) // leading garbage
		base := uint32(time.Date(2026, 7, 29, 8, 0, 0, 0, time.UTC).Unix())
		data.Write(gop(base, 30))
		data.Write(gop(base+2, 30))
		if err := os.WriteFile(src, data.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "out")
		rep := &capture{}
		res, err := Run(context.Background(), Options{Files: []string{src}, OutputDir: out, Location: time.UTC, TZLabel: "UTC+0"}, rep)
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		if len(res.Outputs) != 1 {
			t.Fatalf("%s: expected 1 output, got %d", lang, len(res.Outputs))
		}
		if _, err := os.Stat(res.Outputs[0].Path); err != nil {
			t.Fatalf("%s: output missing: %v", lang, err)
		}
		if _, err := os.Stat(filepath.Join(out, LogFileName)); err != nil {
			t.Fatalf("%s: log file missing: %v", lang, err)
		}
		for _, l := range rep.logs {
			if strings.Contains(l, "%!") || strings.Contains(l, "i18n.") {
				t.Errorf("%s: bad log line: %q", lang, l)
			}
		}
	}
	i18n.Set(i18n.EN)
}
