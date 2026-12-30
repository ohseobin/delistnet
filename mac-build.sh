#!/bin/sh
set -eu
mkdir -p out
for a in arm64:Apple-Silicon amd64:Intel; do
  d=out/${a#*:}/DelistNet2.app/Contents
  mkdir -p "$d/MacOS"
  (cd core && GOOS=darwin GOARCH=${a%:*} CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "../$d/MacOS/DelistNet2" ./cmd/app)
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>CFBundleExecutable</key><string>DelistNet2</string><key>CFBundleIdentifier</key><string>com.delistapp.delistnet2</string><key>CFBundlePackageType</key><string>APPL</string><key>LSUIElement</key><true/></dict></plist>\n' > "$d/Info.plist"
  codesign --force --deep --sign - "out/${a#*:}/DelistNet2.app"
  ditto -c -k --keepParent "out/${a#*:}/DelistNet2.app" "out/DelistNet2-Mac-${a#*:}.zip"
done
