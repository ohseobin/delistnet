# NetMode for Android

Native Android app (Kotlin + AndroidX, `minSdk 26`, `targetSdk 35`) that brings NetMode's three modes — **DoH**, **SNI Split** and **ECH** — to Android phones through a `VpnService`, backed by the same dependency-free Go core (`../core`) that the Windows app uses, bound with `gomobile bind`.

The UI mirrors the desktop app: first-launch **Welcome to DelistNet** screen, sky-blue main screen with the `NET. Mode` mark, the signature line that morphs from an arch into a flowing mint dashed line, the circular **Connect** button, the mode pill (`DoH` / `SNI Split` / `ECH`), the live `00:00:00` timer and the `home` / `menu` bottom bar. Everything is in English and the app stores nothing but its own settings on the device.

---

## How it works (honest scope)

```text
App that follows the Android HTTP proxy (Chrome, WebView, OkHttp, ...)
        │  HTTP CONNECT host:443
        ▼
127.0.0.1:<port>  ── Go core (core/, via gomobile AAR) ──▶  doh | split | ech  ──▶  target
        ▲
VpnService.Builder.setHttpProxy(ProxyInfo.buildDirectProxy("127.0.0.1", port))   (Android 10 / API 29+)
+ unused /32 route into the TUN (packets are drained and discarded, never forwarded)
```

- **The VPN advertises a local HTTP proxy.** `NetModeVpnService` calls `VpnService.Builder.setHttpProxy(...)` (API 29+) so Android offers `127.0.0.1:<port>` as the HTTP proxy of the VPN network. Proxy-aware HTTP stacks — Chrome, WebView, `HttpURLConnection`, OkHttp and most SDKs — send their HTTP/HTTPS `CONNECT` requests to the Go proxy on loopback.
- **No packets are forwarded.** The TUN interface only routes an unused, reserved `/32` (`198.51.100.0/32`, RFC 5737 TEST-NET-2) and a tiny drain thread reads and discards whatever arrives there. Every other connection keeps using the underlying network directly; nothing is faked.
- **What does NOT go through NetMode:** apps that ignore the Android HTTP proxy setting — many games, raw-socket tools, custom network stacks and QUIC/HTTP-3-only traffic. System DNS is not captured either (the proxy resolves the target hostnames itself via DoH for `doh`, `split` and `ech` modes).
- **Engine sockets are protected.** Every outbound socket the Go core opens (`DoH` queries and upstream connections) is passed through a `Protector` callback into `VpnService.protect(fd)`, so the engine's own traffic always bypasses the VPN interface.
- **Modes** are exactly the Go core's modes:
  - `DoH` — resolve the hostname through DNS-over-HTTPS (JSON API) and dial the resolved IP directly.
  - `SNI Split` — split the TLS ClientHello across TCP write segments (`split size` 2–64, default 2 cuts inside the SNI hostname).
  - `ECH` — look up HTTPS/SVCB records for ECH advertisement, then connect with standard TLS (it reports the advertisement; it does not perform the encrypted ECH handshake).
- **Android 10+ is required for the tunnel.** `VpnService.Builder.setHttpProxy` exists from API 29. The app installs on Android 8.0+ (API 26) but `Connect` explains that it needs Android 10 or newer on older devices.
- **Foreground service** — `NetModeVpnService` declares foreground service type `specialUse` (subtype `vpn`, with `FOREGROUND_SERVICE_SPECIAL_USE`), and shows an ongoing notification with the active mode, a live chronometer and a **Disconnect** action.
- **Clean cleanup** — pressing **Disconnect** (in the app or in the notification), revoking the VPN in system settings, choosing another VPN, or swiping the app away from Recents stops the Go engine, closes the TUN file descriptor, removes the notification and resets the state.
- **Changing mode or settings while connected** restarts the engine in place with the new settings.
- **No logs, no telemetry.** Settings live in a private `SharedPreferences` file and are excluded from cloud backup and device transfer. The only request the app itself makes is the GitHub release check when you press **Check for updates** (`https://api.github.com/repos/ohseobin/delistnet/releases/latest`); a release page is only opened for `https://github.com/ohseobin/delistnet/...` URLs.

---

## Project layout

```text
android/
├── app/                             # Android application module (namespace com.netmode.app)
│   ├── build.gradle.kts             # compileSdk 35, minSdk 26, targetSdk 35, versionName 0.4.0
│   ├── proguard-rules.pro
│   └── src/main/
│       ├── AndroidManifest.xml      # INTERNET, FOREGROUND_SERVICE(_SPECIAL_USE), POST_NOTIFICATIONS, VpnService
│       ├── java/com/netmode/app/
│       │   ├── MainActivity.kt          # welcome, home, menu sheet, update check, timer
│       │   ├── NetModeVpnService.kt     # VpnService + Go engine + foreground notification
│       │   ├── NetModeConfig.kt         # SharedPreferences settings (mode, DoH URL, split size, port)
│       │   ├── NetModeState.kt          # connection state shared by service and UI
│       │   ├── SignatureLineView.kt     # arch <-> flowing mint dashed line (560 x 262 geometry)
│       │   ├── ConnectButtonView.kt     # frosted circle, mint ring, pulse rings, labels
│       │   ├── SkyBackgroundView.kt     # sky-blue gradient + radial washes
│       │   └── UpdateChecker.kt         # GitHub latest-release check + semver compare
│       └── res/                     # layouts, drawables, adaptive launcher icons, notification icon
├── bind/                            # Go module: gomobile binding of ../core (package mobile)
│   ├── go.mod / go.sum              # requires golang.org/x/mobile (gobind tool) + ../core via replace
│   └── mobile/mobile.go             # Start / Stop / IsRunning / Version / defaults + Protector
├── scripts/build-core-aar.sh        # gomobile bind -> app/libs/netmode.aar
├── gradle/wrapper/                  # Gradle 8.11.1 wrapper
└── .gitignore                       # app/libs/*.aar is generated, not checked in
```

The Go binding lives in its own module so `core/go.mod` stays dependency-free (stdlib only).

---

## Building

Requirements:

- JDK 17
- Go 1.26+ (the `android/bind` module declares the `gobind` tool)
- Android SDK: platform 35, build-tools 35.0.0, NDK r27 (`27.0.12077973`)
- `gomobile`, pinned to the version the project was built and tested with:

```bash
go install golang.org/x/mobile/cmd/gomobile@v0.0.0-20261210021432-8278c22f72ca
export ANDROID_HOME=/path/to/android-sdk
export ANDROID_NDK_HOME=$ANDROID_HOME/ndk/27.0.12077973
```

Steps (from the `android/` directory):

```bash
# 1. Prepare gomobile's gobind for the bind module (once)
(cd bind && gomobile init && go test ./... -count=1)

# 2. Build the Go core as an Android library (app/libs/netmode.aar)
./scripts/build-core-aar.sh

# 3. Build the APKs
./gradlew assembleDebug      # app/build/outputs/apk/debug/app-debug.apk   (debug-signed, installable)
./gradlew assembleRelease    # app/build/outputs/apk/release/app-release-unsigned.apk
```

The debug APK is signed with the standard Android debug key and can be installed directly (`adb install` or copying it to the phone). The release APK is unsigned, as no signing key is stored in the repository: sign it yourself with `apksigner` (or add a signing config in `app/build.gradle.kts`) before installing.

### CI

`.github/workflows/android-build.yml` (distributed as `NetMode-android-workflow.yml` at the repository root of the release notes when a token cannot push workflow files) runs the same steps on `ubuntu-latest` and uploads the **`netmode-apk`** artifact containing:

- `NetMode.apk` — the debug-signed, directly installable build
- `NetMode-release-unsigned.apk` — unsigned release build

---

## Privacy

- No analytics, no crash reporting, no remote logging.
- Settings (`mode`, `doh_url`, `split_size`, `proxy_port`, `welcome_completed`) are stored in the app's private `SharedPreferences` and excluded from backups.
- The update check only runs when you press **Check for updates** and sends nothing but the standard GitHub API request with a `NetMode/<version>` user agent.
