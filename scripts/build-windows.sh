#!/usr/bin/env bash
# Cross-compiles DVR-Stream-Rescue.exe for Windows (x64) on macOS or Linux.
# Needs the MinGW-w64 compiler:  brew install mingw-w64   (or: apt install gcc-mingw-w64-x86-64)
set -euo pipefail
cd "$(dirname "$0")/.."

if ! command -v x86_64-w64-mingw32-gcc >/dev/null; then
  echo "x86_64-w64-mingw32-gcc not found. Install it:  brew install mingw-w64"
  exit 1
fi

FYNE="$(go env GOPATH)/bin/fyne"
if [ ! -x "$FYNE" ]; then
  echo "→ Installing the fyne packaging tool..."
  go install fyne.io/tools/cmd/fyne@v1.7.5
fi

APP=DVR-Stream-Rescue
mkdir -p dist
rm -f "dist/$APP.exe"

echo "→ Building $APP.exe (Windows x64)..."
# --release adds -H=windowsgui (no console window) and embeds the icon and manifest.
# -static links the MinGW runtime into the .exe so no extra DLLs are needed.
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 \
  CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++ \
  CGO_LDFLAGS="-static" \
  "$FYNE" package --os windows --release --name "$APP" --icon Icon.png

mv "$APP.exe" dist/
echo "Done: dist/$APP.exe"
