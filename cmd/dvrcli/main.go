// Command dvrcli is the console version of DVR Stream Rescue, for testing and debugging.
//
//	go run ./cmd/dvrcli -out ./result -tz 0 /path/to/files_or_folder ...
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/processor"
)

type consoleReporter struct{}

func (consoleReporter) Progress(_ int, f float64, text string) {
	fmt.Fprintf(os.Stderr, "\r%-70s %5.1f%%", text, f*100)
}

func (consoleReporter) Log(msg string) {
	fmt.Fprintf(os.Stderr, "\r%-80s\r", "")
	fmt.Println(msg)
}

func main() {
	out := flag.String("out", "", "output folder (required)")
	tz := flag.String("tz", "0", `time zone: offset in hours from UTC (e.g. 3) or "local"`)
	flag.Parse()
	if *out == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: dvrcli -out DIR [-tz 3|local] FILES_OR_DIRS...")
		os.Exit(2)
	}

	loc, label := time.UTC, "UTC+0 (as in the file)"
	if *tz == "local" {
		loc, label = time.Local, "computer local time"
	} else if h, err := strconv.Atoi(*tz); err == nil && h != 0 {
		loc = time.FixedZone(fmt.Sprintf("UTC%+d", h), h*3600)
		label = loc.String()
	}

	files, err := processor.CollectSWF(flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	start := time.Now()
	_, err = processor.Run(ctx, processor.Options{Files: files, OutputDir: *out, Location: loc, TZLabel: label}, consoleReporter{})
	fmt.Fprintf(os.Stderr, "\r%-80s\r", "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Printf("elapsed: %s\n", time.Since(start).Round(time.Millisecond))
}
