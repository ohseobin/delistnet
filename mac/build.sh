#!/bin/sh
# Builds a universal (Intel + Apple Silicon) DelistNet.app and zips it.
set -eu
cd "$(dirname "$0")/.."
out=mac/dist
app=$out/DelistNet.app
rm -rf "$out"
mkdir -p "$app/Contents/MacOS"
for a in arm64:arm64 amd64:x86_64; do
  (cd core && GOOS=darwin GOARCH=${a%:*} CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "../$out/core-${a%:*}" ./cmd/netmode)
  swiftc -O -target ${a#*:}-apple-macos12 mac/main.swift -o "$out/ui-${a%:*}"
done
lipo -create "$out/core-arm64" "$out/core-amd64" -output "$app/Contents/MacOS/netmode-core"
lipo -create "$out/ui-arm64" "$out/ui-amd64" -output "$app/Contents/MacOS/DelistNet"
cp mac/Info.plist "$app/Contents/Info.plist"
cp LICENSE "$app/Contents/LICENSE"
codesign --force --deep --sign - "$app"
ditto -c -k --keepParent "$app" "$out/DelistNet-mac.zip"
