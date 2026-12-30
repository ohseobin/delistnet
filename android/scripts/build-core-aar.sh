#!/usr/bin/env sh
# Builds the NetMode Go core for Android as android/app/libs/netmode.aar with
# gomobile bind. The AAR is a build artifact and is not checked in.
#
# Requirements:
#   - Go 1.26+ (android/bind declares the gomobile gobind tool)
#   - gomobile: go install golang.org/x/mobile/cmd/gomobile@v0.0.0-20261210021432-8278c22f72ca
#   - Android SDK with platform 35 and NDK r27 (ANDROID_HOME / ANDROID_NDK_HOME)
#   - JDK 17 (JAVA_HOME or javac on PATH)
set -eu

here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
root=$(CDPATH= cd -- "$here/.." && pwd)

mkdir -p "$root/app/libs"
cd "$root/bind"
gomobile bind \
  -target=android \
  -androidapi 26 \
  -javapkg=com.netmode.core \
  -ldflags "-s -w" \
  -o "$root/app/libs/netmode.aar" \
  ./mobile
echo "Built $root/app/libs/netmode.aar"
