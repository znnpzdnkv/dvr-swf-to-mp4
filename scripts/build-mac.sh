#!/usr/bin/env bash
# Builds DVR-Stream-Rescue.app for macOS.
# By default a universal app (Apple Silicon + Intel) is produced.
# Only for this Mac's architecture:  ARCH=native ./scripts/build-mac.sh
set -euo pipefail
cd "$(dirname "$0")/.."

FYNE="$(go env GOPATH)/bin/fyne"
if [ ! -x "$FYNE" ]; then
  echo "→ Installing the fyne packaging tool..."
  go install fyne.io/tools/cmd/fyne@v1.7.5
fi

APP=DVR-Stream-Rescue
mkdir -p dist build
rm -rf "dist/$APP.app"

if [ "${ARCH:-universal}" = "native" ]; then
  echo "→ Building $APP.app ($(uname -m))..."
  "$FYNE" package --os darwin --release --name "$APP" --icon Icon.png
else
  echo "→ Building arm64..."
  CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 CC="clang -arch arm64" \
    go build -trimpath -ldflags "-s -w" -o build/$APP-arm64 .
  echo "→ Building amd64 (Intel)..."
  CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 CC="clang -arch x86_64" \
    go build -trimpath -ldflags "-s -w" -o build/$APP-amd64 .
  echo "→ Creating the universal binary..."
  lipo -create -output build/$APP build/$APP-arm64 build/$APP-amd64
  echo "→ Packaging $APP.app..."
  "$FYNE" package --os darwin --release --name "$APP" --icon Icon.png --executable build/$APP
fi

mv "$APP.app" dist/
echo "Done: dist/$APP.app"
