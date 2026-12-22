# Contributing

Thanks for helping! The most useful contributions are **support for more DVR variants** and
**bug reports with real logs**.

## Reporting a DVR that is not recognized

Open an issue using the “My DVR files are not recognized” template and include:

1. the brand, model and firmware version of the DVR (if known);
2. `DVR-Stream-Rescue_log.txt` from the output folder;
3. the **first 512 bytes** of one `.swf` file as hex — macOS/Linux: `xxd -l 512 file.swf`,
   Windows PowerShell: `Format-Hex -Path file.swf -Count 512`.

Please **never attach real footage** — it may contain private information. If a small sample
without people is needed, mention it in the issue and wait for instructions.

## Development

Requires Go 1.25+. `cmd/dvrcli`, `internal/parser`, `internal/muxer`, `internal/processor` and
`internal/i18n` need no cgo; the GUI additionally needs a C compiler (Fyne), and on Linux
`libgl1-mesa-dev xorg-dev`.

```bash
go test ./...                    # all tests (core packages also with CGO_ENABLED=0)
go vet ./...
go run .                         # GUI
go run ./cmd/dvrcli -out out in/ # CLI
```

Guidelines:

- Keep the parser, muxer and processor free of UI and i18n imports; user-visible strings go through
  `internal/i18n` and must be added to both `en.go` and `ru.go` (`go test ./internal/i18n` checks this).
- Never commit real recordings, personal paths or user data. Tests must generate their own data.
- Format with `gofmt`. One logical change per pull request.
