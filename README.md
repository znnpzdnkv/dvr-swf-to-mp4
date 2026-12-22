# DVR Stream Rescue (`dvr-swf-to-mp4`)

🌐 [Русская документация (README.ru.md)](README.ru.md)

[![Release](https://img.shields.io/github/v/release/znnpzdnkv/dvr-swf-to-mp4)](https://github.com/znnpzdnkv/dvr-swf-to-mp4/releases)
[![CI](https://github.com/znnpzdnkv/dvr-swf-to-mp4/actions/workflows/ci.yml/badge.svg)](https://github.com/znnpzdnkv/dvr-swf-to-mp4/actions)
[![Go version](https://img.shields.io/github/go-mod/go-version/znnpzdnkv/dvr-swf-to-mp4)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Downloads](https://img.shields.io/github/downloads/znnpzdnkv/dvr-swf-to-mp4/total)](https://github.com/znnpzdnkv/dvr-swf-to-mp4/releases)

A standalone, cross-platform desktop utility (GUI + CLI `dvrcli`) written in Go that converts
proprietary **DVR `.swf` archives** (HiSilicon-style H.264 dumps with `00 00 01 FC` / `FD` packet
headers) into ordinary **`.mp4`** files — sorted by recording date, one video per day, with **no
FFmpeg or other software required** and without re-encoding.

![DVR Stream Rescue window — convert DVR .swf to MP4](docs/screenshot-en.png)

## Symptoms & supported files

This tool is for you if:

- you have `.swf` files from a DVR/NVR (after a disk failure, or raw exports) and no player opens them;
- VLC or FFmpeg reports errors such as “invalid data” or NALU / H.264 parse errors on those files;
- one multi-gigabyte file contains recordings from many days mixed together;
- the files are really raw H.264 video wrapped in the recorder's own packets starting with
  `00 00 01 FC` (I-frame, 16-byte header) and `00 00 01 FD` (P-frame, 8-byte header).

Confirmed on real archives from a HiSilicon-based recorder (H.264). The same packet layout is used
by many HiSilicon, XM (Xiongmai) and Dahua-derived recorders, but firmware differs between
vendors — if your files are not recognized, please [open an issue](../../issues/new/choose).
Only files with the `.swf` extension are picked up automatically; see the FAQ below for other extensions.

## Download

Ready-made builds are on the [Releases](../../releases) page:

| Platform | File |
|---|---|
| Windows 10/11 | `DVR-Stream-Rescue-windows-x64.exe` — double-click, no install, no DLLs |
| macOS (Apple Silicon + Intel) | `DVR-Stream-Rescue-macos-universal.zip` |
| Linux | `DVR-Stream-Rescue-linux-x64.tar.gz` |
| Any (command line) | `dvrcli-<os>-<arch>` |

Each release also includes `SHA256SUMS.txt` to verify the downloads.

### First launch and security warnings

The builds are not code-signed with commercial certificates, so the system will warn you:

- **Windows:** “Windows protected your PC” → **More info → Run anyway**.
- **macOS:** right-click the app → **Open** → **Open**, or run `xattr -cr "DVR Stream Rescue.app"` in Terminal.
- **Antivirus tools** sometimes flag unsigned Go binaries with no icon/installer reputation.
  This is a false positive; compare the file with `SHA256SUMS.txt` from the same release
  (`shasum -a 256 <file>` on macOS/Linux, `certutil -hashfile <file> SHA256` on Windows).

## How to use

1. **Output folder** — where to put the videos. The disk should have about as much free space as the
   `.swf` files take, and should not be FAT32 (it cannot hold files over 4 GB).
2. **Source files** — choose one file, several files, or a whole folder (subfolders are searched),
   or drag them into the window.
3. **Time zone** — recordings are split into day folders by their embedded timestamp. If the dates
   are a few hours off compared with the clock shown in the picture, choose the time zone the DVR was set to.
4. Press **Extract videos**. Result: `output/2026-07-29/2026-07-29.mp4` — one folder per day.
   A detailed log is saved next to it as `DVR-Stream-Rescue_log.txt`.

Command line (no GUI, no cgo):

```bash
dvrcli -out ./result -tz 3 /path/to/swf/files
```

## Will it work with my DVR?

Checklist:

- the file starts with packets `00 00 01 FC` / `00 00 01 FD` (or contains many of them after some junk);
- the video codec is **H.264** (H.265 blocks are skipped with a warning in the log);
- the extension is `.swf` (see FAQ).

**FAQ**

- *My recovered file has the extension `.264`, `.h264`, `.dav` or `.bin`.* The program selects only
  `*.swf` files. If the content is the same raw stream, copy or rename the file to `.swf` and add it.
  Support for other extensions is planned; open an issue if you need it.
- *The result is empty or “no DVR video found”.* Look at `DVR-Stream-Rescue_log.txt` in the output folder:
  it shows how much data was skipped and why. Please attach it to an issue (never the footage itself).

## Privacy

Everything runs on your computer. Source files are only read — never modified, moved or deleted —
and nothing is uploaded anywhere. The program makes no network connections and collects no telemetry.

## Troubleshooting

| Problem | What to do |
|---|---|
| Windows SmartScreen warning | **More info → Run anyway** |
| macOS says the app is damaged or cannot be opened | right-click → **Open**, or `xattr -cr "DVR Stream Rescue.app"` |
| Antivirus flags the .exe | false positive on unsigned Go builds; verify `SHA256SUMS.txt` |
| Videos are not created | read `DVR-Stream-Rescue_log.txt` in the output folder |
| Day folders are off by a few hours | choose the DVR's time zone in step 3 |
| “Not enough disk space” / files over 4 GB fail | use a disk with more space and a non-FAT32 file system (NTFS, exFAT, APFS) |
| Windows: the window does not start in a virtual machine | the GUI needs OpenGL 2.1; try the `dvrcli` console version |

When reporting a problem, attach the log file and (for unrecognized formats) the first bytes of a
file — see [CONTRIBUTING.md](CONTRIBUTING.md). **Never attach your footage.**

## How it works

1. **Indexing.** Each `.swf` is read as a stream (1 MB buffer; memory use does not grow with file size).
   Packets are validated (`0 < length ≤ 15 MB`, fits in the file, payload starts with an H.264 start
   code). Junk, audio and truncated tails are skipped with re-synchronisation. Only GOP boundaries
   are indexed (~40 bytes per GOP).
2. **Grouping.** GOPs are split by day in the chosen time zone and sorted by time. Duplicates from
   overlapping files are removed. If a day contains several different streams (another camera or
   resolution means different SPS/PPS), they are saved as separate files `YYYY-MM-DD_streamN.mp4`.
3. **Joining.** Frames are read straight from the source files using the index; the recorder's
   headers are dropped, Annex-B is converted to AVCC, SPS/PPS go into `avcC`, durations come from
   each block's FPS (90 kHz timescale). Output is written as `*.part` and renamed only on success;
   existing files are never overwritten (`_1`, `_2`, ...). Files over 4 GB are supported.

Code layout:

```
main.go                  GUI entry point
cmd/dvrcli/              command-line version
internal/parser/         streaming .swf parser: resync, GOP index, SPS/PPS
internal/muxer/          native MP4 writer (64-bit mdat, co64, files > 4 GB, variable FPS)
internal/processor/      pipeline: index → group by date → dedupe → join
internal/ui/             Fyne interface
internal/i18n/           English and Russian strings
scripts/                 .app and .exe build scripts
```

## Limitations

- H.264 only.
- If one archive contains several cameras with byte-identical encoder settings (identical SPS/PPS),
  they cannot be told apart and a day's recordings end up in one file.
- Only `.swf` files are selected automatically.

## Building from source

Requires Go 1.25+ and a C compiler (Fyne uses cgo; on Linux also `libgl1-mesa-dev xorg-dev`).

```bash
go run .                          # run the GUI
go run ./cmd/dvrcli -out out in/  # run the CLI (no cgo needed)
go test ./...                     # tests
bash scripts/build-mac.sh            # → dist/DVR-Stream-Rescue.app (universal)
bash scripts/build-windows.sh        # → dist/DVR-Stream-Rescue.exe (cross-compile; needs mingw-w64)
```

`DVR_SHOT=/abs/path/shot.png go test ./internal/ui -run TestShot` renders the window to a PNG
(see the test for options).

## Contributing

Support for more DVR variants is the most useful contribution — see [CONTRIBUTING.md](CONTRIBUTING.md).
Please run `go vet ./... && go test ./...` before opening a pull request.

## License

[MIT](LICENSE)
