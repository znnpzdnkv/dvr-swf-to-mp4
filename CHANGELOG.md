# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [1.0.0] - 2026-12-22

### Added
- GUI (Fyne) and CLI (`dvrcli`) for recovering video from proprietary `.swf` DVR archives
  (HiSilicon / Dahua / XM packet layout, `00 00 01 FC` / `FD`, H.264).
- Streaming parser with re-synchronisation after damage and junk.
- Grouping of recordings by date in a chosen time zone; duplicate removal for overlapping files.
- Native MP4 writer: no FFmpeg, files over 4 GB, variable frame rate, multiple streams per day saved separately.
- English and Russian interface, following the system language.
- Pre-flight warnings about free disk space and FAT32.
- Release workflow: Windows, macOS (universal), Linux and `dvrcli` builds with `SHA256SUMS.txt`.
