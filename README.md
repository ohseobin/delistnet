> **DelistNet** is based on [NetMode](https://github.com/anormal-kim/NetMode) by anormal-kim (MIT). It adds a macOS menu bar app (`mac/`).

# NetMode

[![Build](https://github.com/ohseobin/delistnet/actions/workflows/build.yml/badge.svg)](https://github.com/ohseobin/delistnet/actions/workflows/build.yml)

**A mode-selectable network utility** — one dependency-free Go core with native Windows desktop and Android apps, for DNS-over-HTTPS, TLS ClientHello (SNI) splitting, and ECH advertisement checks.

**Website:** [https://net.delistapp.com](https://net.delistapp.com) — source in [`docs/`](docs/) (static HTML/CSS/JS, no trackers).

> **v0.3** replaces the v0.2 browser-hosted UI with a native **C# / .NET 8 WPF** Windows desktop app (`windows-wpf/`) that ships as one self-contained `NetMode.exe`, adds a **safe automatic Windows System Proxy** (with crash recovery), a **system tray icon**, and bundles the Go proxy engine `netmode-core.exe` inside `NetMode-Setup.exe`.
>
> **v0.4.0 (Android)** adds a native Android app (`android/`, Kotlin, Android 10+) built from the very same Go core through `gomobile bind` — a `VpnService` that advertises NetMode's local HTTP proxy to Android, with the same Welcome screen, signature line, Connect circle, mode selector, timer and menu. See [The Android App](#the-android-app-vpnservice--go-core).

---

## v0.3 Status

| Feature | Status | What it actually does |
|---|---|---|
| Native WPF desktop app | ✅ Working | `windows-wpf/NetMode.Wpf.csproj` (`net8.0-windows`, WPF/XAML, `UseWindowsForms` only for the tray `NotifyIcon`), published self-contained (`win-x64`) so no .NET install is required |
| Onboarding screen | ✅ Working | First-launch white screen with the bundled illustration, `Welcome to DelistNet` and the deep-navy `Let's Go` button; persisted in `%AppData%\NetMode\config.json` |
| Main screen | ✅ Working | Sky-blue gradient, `NET. Mode` mark, circular Connect button with mint glow + pulse rings when connected, live `00:00:00` timer, mode dropdown (DoH / SNI Split / ECH), responsive wide ↔ narrow layout |
| Signature line animation | ✅ Working | Native WPF `Path` + `StreamGeometry`: morphs in 0.62 s from a rounded arch (`Not connected...`) into a flat glowing mint dashed line that flows left-to-right (`StrokeDashArray` + animated `StrokeDashOffset`) |
| Menu / settings drawer | ✅ Working | DoH URL, SNI split size (2–64), local proxy port (`127.0.0.1:<port>`), **System Proxy auto-toggle** (default ON), `Start minimized to tray`, `Check for updates`, `Reset Welcome Screen`, version, privacy notice, honest note on driver-level scope |
| System tray icon | ✅ Working | `NotifyIcon` with `Open NetMode`, `Connect / Disconnect`, `Exit`; closing the window hides to the tray and keeps the proxy running; `Exit` always stops `netmode-core.exe` and restores the original Windows proxy |
| Safe Windows system proxy | ✅ Working | Snapshots `ProxyEnable`, `ProxyServer`, `ProxyOverride` under `HKCU\...\Internet Settings`, writes a crash-recovery backup, applies `127.0.0.1:<port>` and notifies WinINET (`InternetSetOptionW`) — see [System Proxy](#safe-windows-system-proxy) |
| Go proxy engine | ✅ Working | `core/` unchanged in behaviour (only `core.Version` bumped to `v0.3.1`): local HTTP CONNECT proxy on `127.0.0.1` with `doh`, `split`, `ech` modes |
| Go core supervisor | ✅ Working | `NetMode.exe` launches `netmode-core.exe` from its own folder, waits until `127.0.0.1:<port>` is listening, reports crashes, and kills the engine on Disconnect / Exit |
| Update check | ✅ Working | `Check for updates` calls `https://api.github.com/repos/ohseobin/delistnet/releases/latest`; when a newer release exists a native Yes/No dialog offers to open the release page — only URLs under `https://github.com/ohseobin/delistnet/` are ever opened |
| `NetMode-Setup.exe` installer | ✅ Working | `installer/NetMode.iss` (Inno Setup 6) packages `NetMode.exe` + `netmode-core.exe` + `NetMode.ico`; built by the `windows-wpf-installer` CI job |
| Android app (`.apk`) | ✅ Working (v0.4.0, Android 10+) | `android/` — Kotlin app + `VpnService` that advertises `127.0.0.1:<port>` as the system HTTP proxy (API 29+) + the Go core bound with `gomobile bind`; see [The Android App](#the-android-app-vpnservice--go-core) |

**What v0.3 does NOT do (honest scope)**

- **It is not a VPN or a kernel driver.** The automatic system proxy covers **browsers and apps that respect the Windows system proxy (WinINET)** — Chrome, Edge, Discord, VS Code, Electron apps, and anything else that reads the Windows Internet Settings. Games, consoles, UWP network stacks and apps that ignore the system proxy will **not** go through NetMode without a kernel-mode driver (WFP/TUN), which is **not included in v0.3** and is on the roadmap.
- It does **not** perform the encrypted ECH handshake. Go's standard library does not expose an ECH client, so `ech` mode reports whether a domain advertises ECH and connects with standard TLS.
- It does **not** proxy plain HTTP requests (`GET http://...` returns 405). It is an HTTPS `CONNECT` tunnel proxy.
- It does **not** save browsing history or traffic logs to disk.
- It does **not** change or delete your existing proxy settings on uninstall — the Windows proxy is restored whenever NetMode disconnects or exits (see below).

**What the Android app does NOT do (honest scope)**

- **It does not forward raw packets.** The `VpnService` interface exists to publish NetMode's local HTTP proxy to Android (`VpnService.Builder.setHttpProxy`, Android 10 / API 29+). Only an unused reserved `/32` is routed into the TUN and that traffic is drained and discarded. Apps that **ignore the Android HTTP proxy setting** — many games, raw-socket tools, custom stacks and QUIC/HTTP-3-only traffic — connect directly and do **not** go through NetMode. System DNS is not captured either.
- It needs **Android 10 (API 29) or newer** for the tunnel. The app still installs on Android 8.0+ (API 26) and says so when you press Connect on an older device.
- Like the Windows build, `ech` mode only **reports** ECH advertisement and connects with standard TLS.

---

## Architecture (v0.3)

```text
┌──────────────────────────────┐        ┌──────────────────────────────┐
│  NetMode.exe (WPF, .NET 8)   │        │  netmode-core.exe (Go)       │
│  window, tray icon, settings │──spawns│  local HTTP CONNECT proxy    │
│  system proxy apply/restore  │──waits─▶│  127.0.0.1:<port>            │
└──────────────┬───────────────┘  TCP   │  --mode doh|split|ech        │
               │ HKCU\...\Internet Settings (snapshot → apply → restore) │
               ▼                        └──────────────────────────────┘
     Windows system proxy  ──▶  browsers / WinINET apps  ──▶  NetMode local proxy  ──▶  target
```

- `NetMode.exe` is the only process the user launches. It owns the UI, the tray icon, the settings file and the Windows system proxy.
- On **Connect** it starts `netmode-core.exe` (next to `NetMode.exe`, `CreateNoWindow`, `--no-update-check`) and waits until `127.0.0.1:<port>` is listening. If the port is already in use or the engine exits early, the error (including the engine's last message) is shown as a toast and the app stays disconnected.
- On **Disconnect / Exit / unhandled exception / Windows session end** it kills the engine and restores the original proxy values.
- If Windows was shut down hard or `NetMode.exe` was killed in Task Manager while connected, the **next launch** sees `%AppData%\NetMode\proxy-backup.json` and restores the original proxy automatically (and clears any orphaned `netmode-core.exe` from the same install folder).

---

## The Desktop App (native WPF)

### Onboarding screen (first launch only)

- Pure white screen with the bundled line-art illustration (`Assets/welcome-illustration.png`), **`Welcome to DelistNet`** and the deep-navy **`Let's Go`** button.
- Wide layout: illustration centred, title bottom-left, button bottom-right. Narrow layout: illustration, title and a wide button stacked vertically.
- `Let's Go` stores `welcome_completed: true` in `%AppData%\NetMode\config.json`. **Reset Welcome Screen** in the menu brings it back.

### Main screen

- Sky-blue gradient background (`#B5DCFF` → `#A8D6FF` → `#8EC5FA` with two soft radial washes) and the **`NET. Mode`** logo mark at the top-left (centred on narrow windows).
- **Connect circle** — frosted circular button with the logo mark and a bold label: `Connect` → `Connecting...` → `Connected` (hover shows `Disconnect`). While connected it gets a mint ring, soft glow and two slow outer pulse rings.
- **Mode selector** below the circle — frosted pill that opens a dropdown: `DoH`, `SNI Split`, `ECH`. Changing the mode while connected restarts `netmode-core.exe` with the new mode.
- **Live timer** — `00:00:00` counting up from the moment the connection is live, with a pulsing mint dot.
- **The signature line** — a native WPF `Path` (`StreamGeometry`) animated by a 0.62 s cubic-bezier `(0.65, 0, 0.35, 1)` morph:
  - Disconnected: rises into a rounded arch above the logo mark, status **`Not connected...`**, gentle breathing glow.
  - Connecting: flattens into a mint-soft dashed stream.
  - Connected: one straight line with a white→mint→white gradient, glowing mint dashed flow (`15 17` dash pattern, `StrokeDashOffset` loop every 0.82 s); status **`Connected · <mode>`** with `Local proxy · 127.0.0.1:<port>` below (and `· System proxy on` when active).
- **Bottom navigation bar** — white divider with `home` and `menu` buttons.

### Menu drawer

The `menu` button (or `menu` in the tray, or the drawer's close button / `Esc` / clicking the scrim) opens a frosted right-side drawer; the main screen behind it is blurred natively with a WPF `BlurEffect`.

- **Local proxy** — DoH server URL, SNI split segment size (stepper `−` / `+`, 2–64), local proxy port (`127.0.0.1 : <port>`), **System Proxy toggle** (`Apply to all browsers & supported apps`, default ON) with an explanation of what it changes, loopback-only note, **Save changes**.
- **Startup** — `Start minimized to tray`.
- **Updates** — `Check for updates`, status line, `Open Releases`.
- **About** — version `v0.3.1`, privacy note (no logs), a scope note that non-proxy-aware apps/games need a kernel driver (roadmap), `Reset Welcome Screen`, `GitHub repository`.

Settings are validated in the UI (DoH URL must be `https://` or `http://` with a host; split size 2–64; port 1–65535). Saving while connected restarts the engine with the new settings and re-applies the system proxy if it is on.

### System tray

- Tray icon from `NetMode.ico` (embedded as a WPF `Resource`, with a fallback to the executable icon).
- Context menu: **Open NetMode**, **Connect / Disconnect** (label follows state), **Exit**.
- Single-click or double-click opens the window. Closing the window (`X` or `Alt+F4`) hides it to the system tray and keeps `netmode-core.exe` and the Windows system proxy running; the first hide shows a one-time balloon tip (`NetMode is still running in the system tray. Right-click the icon and choose Exit to quit.`). **Exit** in the tray menu is the only way to quit — it stops the engine, restores the original system proxy and removes the tray icon. With `Start minimized to tray`, the window simply is not shown at launch.
- Single instance: launching `NetMode.exe` again shows the window of the running instance.

### Window chrome and responsiveness

- Borderless `WindowChrome` window, default **1120×630** (16:9), resizable, minimum 420×560; drag anywhere on the background to move, double-click to maximise, `Esc` closes the menu.
- Wide (`≥ 780 px`): controls left, signature line right. Narrow (`< 780 px`): brand centred, line visualisation and status on top, Connect circle, mode pill and timer stacked below.
- All UI strings, code, comments and commits are in English.

---

## The Android App (VpnService + Go core)

Native Android app in `android/` (Kotlin + AndroidX, `minSdk 26`, `targetSdk 35`, version `0.4.0`), backed by the same dependency-free Go core through **`gomobile bind`** (`android/bind/` → `netmode.aar`, ABIs `arm64-v8a` and `armeabi-v7a`).

- **Same look, mobile layout** — first-launch **`Welcome to DelistNet`** screen with the bundled illustration and the navy **`Let's Go`** button (stored in private `SharedPreferences`, **Reset Welcome Screen** in the menu brings it back); sky-blue main screen with the **`NET. Mode`** mark, the signature line that morphs in 0.62 s from a rounded arch into a flowing mint dashed line, the circular **Connect** button with mint ring and pulse rings, the mode pill (`DoH` / `SNI Split` / `ECH`), the **`Connected · <mode>`** status with `Local proxy · 127.0.0.1:<port>`, the live `00:00:00` timer and the `home` / `menu` bottom bar.
- **Menu sheet** — default mode, DoH server URL, SNI split segment size (stepper 2–64), local proxy port (1024–65535), **Save changes**, **Check for updates** (GitHub latest release; a newer release offers to open its release page, only `https://github.com/ohseobin/delistnet/...` URLs are ever opened), **Open Releases**, version + honest scope note, **Reset Welcome Screen** and the GitHub repository link. Saving while connected restarts the engine with the new settings.
- **How the VPN is wired** — `NetModeVpnService` calls `VpnService.Builder.setHttpProxy(ProxyInfo.buildDirectProxy("127.0.0.1", port))` (API 29+), adds an unused reserved `/32` route (`198.51.100.0/32`) whose traffic a drain thread reads and discards (no packet forwarding), excludes NetMode itself with `addDisallowedApplication`, and starts the Go proxy on `127.0.0.1:<port>` in the selected mode. The engine's own sockets go through a `Protector` callback into `VpnService.protect(fd)` so they always bypass the VPN.
- **Foreground service** — `foregroundServiceType="specialUse"` (subtype `vpn`) with the `FOREGROUND_SERVICE_SPECIAL_USE` permission; the ongoing notification shows the mode and a live chronometer and has a **Disconnect** action.
- **Clean cleanup** — **Disconnect**, revoking the VPN, switching to another VPN, or swiping the app away from Recents stops the Go engine, closes the TUN descriptor and removes the notification.
- **Privacy** — no logs, no telemetry; settings stay in private `SharedPreferences` and are excluded from backup and device transfer.
- **Traffic that goes through NetMode** — apps that follow the Android system HTTP proxy: Chrome, WebView, `HttpURLConnection`, OkHttp and most SDKs. Apps that ignore the system proxy (many games, raw-socket tools, QUIC/HTTP-3-only traffic) bypass it (see the honest-scope notes under [v0.3 Status](#v03-status)).

See [`android/README.md`](android/README.md) for the build steps.

---

## Safe Windows System Proxy

Implemented in `windows-wpf/Services/SystemProxyService.cs`. The default toggle is **ON**.

**Before changing anything** (on Connect):

1. Read the current values of `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`: `ProxyEnable` (DWORD), `ProxyServer` (string), `ProxyOverride` (string) — including whether each value existed at all.
2. Persist that snapshot to **`%AppData%\NetMode\proxy-backup.json`** *before* touching the registry, so even a hard crash cannot lose the original settings.
3. Set `ProxyEnable = 1`, `ProxyServer = 127.0.0.1:<port>`, `ProxyOverride = <local>;localhost;127.*;10.*;172.16.*;192.168.*`.
4. Call WinINET `InternetSetOptionW(0, INTERNET_OPTION_SETTINGS_CHANGED (39), ...)` and `InternetSetOptionW(0, INTERNET_OPTION_REFRESH (37), ...)` so Chrome, Edge, Discord, VS Code, Electron apps and other WinINET readers pick the change up immediately.

**Restore** puts the exact original values back (or deletes a value that did not exist before) and notifies WinINET again. It runs on:

- **Disconnect** (button, tray, mode/setting restart),
- **App exit** (tray `Exit`, Windows session end, `Application.OnExit`),
- **Unhandled exceptions** (`AppDomain.CurrentDomain.UnhandledException` and `DispatcherUnhandledException`),
- **SessionEnding** (Windows shutdown / logoff),
- **Next app launch** when `%AppData%\NetMode\proxy-backup.json` still exists (crash recovery),
- and before applying a new port if a stale backup is still present.

**Safety rules**

- Restore only writes the original values back if the current `ProxyServer` is still the one NetMode wrote (`127.0.0.1:<port>`). If you changed the Windows proxy yourself in the meantime, your newer setting is left untouched and only the backup file is removed.
- Restore is idempotent and best-effort: if a write fails, the backup file is kept so a later attempt or the next launch can retry.
- If the backup file is unreadable, the registry is not modified; the stale file is dropped.
- Turning the toggle OFF means NetMode never touches the Windows proxy at all — you can still use `127.0.0.1:<port>` manually (for example with `curl` or a browser proxy extension).
- Uninstalling removes only the program files in `{app}`; settings and the proxy backup stay in `%AppData%\NetMode`. Close NetMode from the tray before uninstalling so the proxy is restored first.

---

## The 3 Modes (Go core, `core/`)

| Mode | One-line description | Example |
|---|---|---|
| `doh` | Every target hostname is resolved through DoH and dialed directly by IP (the system resolver is never used) | `netmode-core.exe --mode doh` |
| `split` | Splits the TLS ClientHello across multiple TCP segments (default two-segment split cuts inside the SNI hostname) | `netmode-core.exe --mode split --split-size 2` |
| `ech` | Before connecting, checks HTTPS/SVCB records for ECH advertisement and connects with standard TLS | `netmode-core.exe --mode ech` |

`netmode-core.exe` is the Go proxy engine (`core/cmd/netmode`), built with `-H=windowsgui`. It supports the console CLI (`--mode`, `--listen`, `--doh-url`, `--split-size`, `--split-delay-ms`, `--check <domain>`, `--no-update-check`, `--version`, `--help`); the v0.2 `--headless` and `--gui` flags are still accepted as harmless compatibility options (the desktop UI is now the WPF `NetMode.exe`, so `--gui` no longer opens a browser window). Started without arguments it prints usage and exits. The WPF app launches it with:

```text
netmode-core.exe --mode <doh|split|ech> --listen 127.0.0.1:<port> --doh-url <url> --split-size <n> --no-update-check
```

---

## Settings & Privacy

NetMode stores only app data in the OS user configuration folder — never inside the program folder or the repository:

- `%AppData%\NetMode\config.json` — `schema`, `mode`, `doh_url`, `split_size`, `proxy_port`, `welcome_completed`, `system_proxy_enabled`, `start_minimized` (v0.2 files load unchanged; `system_proxy_enabled` defaults to `true` when missing). Missing or corrupt files fall back to safe defaults.
- `%AppData%\NetMode\proxy-backup.json` — exists only while NetMode owns the Windows system proxy (the original `ProxyEnable` / `ProxyServer` / `ProxyOverride` snapshot).

- No browsing logs, visited hosts, or traffic contents are written to disk.
- No telemetry. The only network request the app itself makes is the GitHub Releases API call when you press **Check for updates** (and the Go core's own `--no-update-check` flag is passed so the engine does not call GitHub on its own).
- The update check bypasses the system proxy (`UseProxy = false`) and will only open `https://github.com/ohseobin/delistnet/...` URLs.

---

## Repository Layout

```text
NetMode/
├── .github/
│   └── workflows/
│       ├── build.yml                # CI: core-tests-linux (fmt/vet/test) + windows-wpf-installer (WPF publish + Inno Setup)
│       └── android-build.yml        # CI: gomobile bind + Android Gradle build -> netmode-apk artifact (see NetMode-android-workflow.yml)
├── core/                            # Go module: github.com/ohseobin/delistnet/core (stdlib only)
│   ├── go.mod
│   ├── config.go                    # Version (v0.3.1), Mode enum (doh/split/ech), defaults, validation (+ optional Protect hook)
│   ├── doh.go / split.go / ech.go   # the three modes
│   ├── proxy.go                     # local HTTP CONNECT proxy
│   ├── protect.go                   # socket protector adapter for Config.Protect (used by the Android app)
│   ├── update.go                    # GitHub release check, semver comparison, URL allow-list
│   └── cmd/netmode/                 # Go entry point -> netmode-core.exe
│       ├── main.go                  # console CLI proxy (--mode/--listen/--doh-url/--split-size/--no-update-check/--check/--version/--help)
│       ├── console_windows.go / console_other.go  # attach to the parent console on Windows (no-op elsewhere)
│       ├── update_notify.go         # console update notice + platform update prompt hook
│       ├── update_popup_windows.go / update_popup_other.go  # native Windows update dialog (no-op elsewhere)
│       └── rsrc_windows_amd64.syso  # embedded Windows icon + version resource
├── windows-wpf/                     # v0.3 native WPF desktop app (C# / .NET 8)
│   ├── NetMode.Wpf.csproj           # net8.0-windows, UseWPF, UseWindowsForms (NotifyIcon), ApplicationIcon, Version 0.3.1
│   ├── app.manifest                 # PerMonitorV2 DPI awareness, Windows 10/11 supportedOS
│   ├── AssemblyInfo.cs
│   ├── App.xaml / App.xaml.cs       # single instance, crash recovery, unhandled exception + SessionEnding cleanup
│   ├── MainWindow.xaml / .cs        # onboarding, main view, signature line, menu drawer, toast, layout
│   ├── Themes/Theme.xaml            # palette, button/textbox/toggle styles
│   ├── Models/AppConfig.cs          # config.json model
│   ├── Services/
│   │   ├── ConfigService.cs         # %AppData%\NetMode\config.json load/save/normalize
│   │   ├── SystemProxyService.cs    # snapshot -> backup -> HKCU Internet Settings -> WinINET notify -> restore
│   │   ├── CoreProcessService.cs    # spawn/stop netmode-core.exe, wait for 127.0.0.1:<port>, crash messages
│   │   ├── TrayService.cs           # NotifyIcon + context menu
│   │   └── UpdateService.cs         # GitHub Releases check, semver, URL allow-list
│   └── Assets/                      # welcome-illustration.png, logo-mark.png, NetMode.ico (WPF Resource, bundled in NetMode.exe)
├── installer/
│   ├── NetMode.iss                  # Inno Setup script -> installer\dist\NetMode-Setup.exe
│   └── assets/NetMode.ico           # multi-resolution icon (16-256 px), also embedded in NetMode.exe
├── android/                         # v0.4.0 native Android app (Kotlin + AndroidX, Android 10+)
│   ├── app/                         # com.netmode.app: MainActivity, NetModeVpnService, views, resources, adaptive icons
│   │   └── src/main/java/com/netmode/app/
│   │       ├── MainActivity.kt          # welcome, home, menu sheet, update check, timer
│   │       ├── NetModeVpnService.kt     # VpnService (+ setHttpProxy) + Go engine + foreground notification
│   │       ├── NetModeConfig.kt / NetModeState.kt
│   │       ├── SignatureLineView.kt / ConnectButtonView.kt / SkyBackgroundView.kt
│   │       └── UpdateChecker.kt
│   ├── bind/                        # Go module binding ../core with gomobile (package mobile: Start/Stop/IsRunning/Protector)
│   ├── scripts/build-core-aar.sh    # gomobile bind -> app/libs/netmode.aar (not checked in)
│   └── README.md                    # Android architecture, honest scope and build steps
├── docs/                            # Official website (https://net.delistapp.com) — static HTML/CSS/JS, no trackers
│   ├── index.html                   # Single-page site: hero, download cards (Windows + Android), modes, FAQ
│   ├── styles.css / app.js          # Styles and GitHub Releases lookup (no dependencies, no cookies)
│   └── assets/                      # Icons, illustrations, OG card, self-hosted Inter font
├── .gitignore
├── LICENSE                          # MIT
└── README.md
```

---

## CI (GitHub Actions, `windows-latest` + `ubuntu-latest`)

`.github/workflows/build.yml` has two jobs:

1. **`core-tests-linux`** (`ubuntu-latest`): `gofmt -l .` check → `go vet ./...` → `go test ./... -count=1 -v` → Linux binary smoke test (`--version`, `--help`).
2. **`windows-wpf-installer`** (`windows-latest`, needs job 1):
   - Set up Go + .NET 8 SDK
   - `go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/netmode-core.exe ./cmd/netmode` (in `core/`)
   - `dotnet publish windows-wpf/NetMode.Wpf.csproj -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o windows-wpf/publish`
   - Verify `windows-wpf/publish/NetMode.exe` exists and copy `netmode-core.exe` next to it
   - `choco install innosetup -y --no-progress`
   - Compile with `ISCC.exe installer\NetMode.iss /DAppVersion=<version from core/config.go>` → **`installer/dist/NetMode-Setup.exe`**
   - Upload artifact **`netmode-setup-exe`** (`retention-days: 30`)

> If your GitHub token cannot push workflow files (the `workflow` scope is not granted), commit everything else and add `.github/workflows/build.yml` through the GitHub web UI (or apply the identical copy distributed with the release notes as `NetMode-build-workflow.yml`).

Download: repository **[Actions](https://github.com/ohseobin/delistnet/actions/workflows/build.yml)** → latest **Build** run → **Artifacts** → `netmode-setup-exe`.

> The executables are unsigned, so Windows SmartScreen may show an "Unknown publisher" warning until a code-signing certificate is configured.

### Android build (`.github/workflows/android-build.yml`)

A separate workflow (`android-build.yml`, `ubuntu-latest`) keeps the Windows pipeline untouched. It runs `go test ./...` on `android/bind`, builds the Go core with `gomobile bind -target=android/arm64,android/arm` into `android/app/libs/netmode.aar`, then runs `./gradlew assembleDebug assembleRelease` and uploads the **`netmode-apk`** artifact with `NetMode.apk` (debug-signed, directly installable) and `NetMode-release-unsigned.apk`.

Because tokens without the `workflow` scope cannot push files under `.github/workflows/`, the same file is distributed as **`NetMode-android-workflow.yml`**; add it as `.github/workflows/android-build.yml` through the GitHub web UI (Add file → Create new file → paste → Commit) to enable Android CI.

Download: repository **[Actions](https://github.com/ohseobin/delistnet/actions)** → latest **Android** run → **Artifacts** → `netmode-apk`.

---

## Building Locally

### 1. Go core (works on any OS)

Requires **Go 1.23+** (no external dependencies).

```bash
cd core
gofmt -l .
go vet ./...
go test ./... -count=1 -v

# Windows proxy engine (amd64, GUI subsystem, embedded icon + version resource)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" \
  -o dist/netmode-core.exe ./cmd/netmode
```

### 2. WPF app (Windows + .NET 8 SDK)

```powershell
dotnet publish windows-wpf\NetMode.Wpf.csproj -c Release -r win-x64 --self-contained true `
  -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o windows-wpf\publish

# The proxy engine must sit next to NetMode.exe
copy core\dist\netmode-core.exe windows-wpf\publish\netmode-core.exe

# Run it
.\windows-wpf\publish\NetMode.exe
```

For a quick debug build during development: `dotnet build windows-wpf\NetMode.Wpf.csproj -c Debug -r win-x64` (copy `netmode-core.exe` into the output folder next to `NetMode.exe`).

### 3. Installer (Windows + Inno Setup 6)

```powershell
iscc installer\NetMode.iss /DAppVersion=0.3.1
# Output: installer\dist\NetMode-Setup.exe
```

### 4. Android app (`.apk`)

Requires **JDK 17**, **Go 1.26+**, Android SDK platform 35 + build-tools 35.0.0 + **NDK r27** (`27.0.12077973`) and `gomobile`:

```bash
go install golang.org/x/mobile/cmd/gomobile@v0.0.0-20261210021432-8278c22f72ca
export ANDROID_HOME=/path/to/android-sdk
export ANDROID_NDK_HOME=$ANDROID_HOME/ndk/27.0.12077973

cd android/bind && gomobile init && go test ./... -count=1 && cd ..
./scripts/build-core-aar.sh          # -> android/app/libs/netmode.aar (arm64-v8a + armeabi-v7a)
./gradlew assembleDebug             # -> app/build/outputs/apk/debug/app-debug.apk (debug-signed, installable)
./gradlew assembleRelease           # -> app/build/outputs/apk/release/app-release-unsigned.apk
```

See [`android/README.md`](android/README.md) for details and the honest traffic-routing scope.

---

## How It Works

**Connect (System Proxy ON, the default)**

1. `NetMode.exe` checks that `127.0.0.1:<port>` is free and starts `netmode-core.exe` with the selected mode; it waits up to 8 s for the port to be listening.
2. It snapshots the current Windows proxy values into memory and `proxy-backup.json`, then writes `ProxyEnable=1`, `ProxyServer=127.0.0.1:<port>`, `ProxyOverride=<local>;localhost;127.*;10.*;172.16.*;192.168.*` and calls `InternetSetOptionW` (39, 37).
3. Browsers and WinINET apps now send HTTPS `CONNECT` requests to the local Go proxy, which applies the chosen mode (DoH resolution, ClientHello splitting, or ECH advertisement check) and relays the tunnel.

**Disconnect**

1. `netmode-core.exe` is killed (process tree, 3 s wait).
2. The original `ProxyEnable` / `ProxyServer` / `ProxyOverride` values are written back and WinINET is notified; `proxy-backup.json` is deleted.

**Signature line**

`MainWindow.xaml.cs` computes the same `560 × 262` path as the v0.2 SVG (`M`/`L`/`C` with a 0.5523 circle constant) on every animation tick, interpolating a `lift` factor between `1` (arch, 152 px high) and `0` (flat baseline) with a cubic-bezier solver. Connected state switches the stroke to the mint gradient, applies the `15 17` dash pattern and runs a repeating `StrokeDashOffset` animation on both the line and its blurred glow.

---

## Security & Limitations

- NetMode is a **general-purpose, educational/privacy network utility**. It does not embed lists of circumvention sites or ISP-specific evasion payloads; it only implements standard DNS/TLS behaviour.
- The proxy has no authentication, so it binds **`127.0.0.1` (loopback) only**. The port field only accepts `127.0.0.1:<port>`.
- The system proxy covers WinINET-aware apps only (see [What v0.3 does NOT do](#what-v03-does-not-do-honest-scope)); a kernel driver for non-proxy-aware apps/games is roadmap work.
- Registry writes are per-user (`HKCU`), so no administrator rights are needed to use NetMode (the installer itself offers a per-user install).
- The update dialog only opens URLs under `https://github.com/ohseobin/delistnet/`; any other URL is rejected.
- If `NetMode.exe` is killed hard while connected, the Windows proxy stays pointed at `127.0.0.1:<port>` until the next launch of NetMode (which restores it automatically) or until you clear it in Windows Settings → Network & Internet → Proxy.

---

## Roadmap

- [x] **v0.1** — Go core with three real modes (`doh`, `split`, `ech`) + Windows console executable + launch update check
- [x] **v0.2** — Embedded web desktop UI, embedded multi-size icon, `NetMode-Setup.exe` installer pipeline
- [x] **v0.3** — Native C# / .NET 8 WPF app (`windows-wpf/`) with onboarding, Connect screen, signature line morph + dash flow, settings drawer, system tray, safe automatic Windows system proxy with crash recovery, Go core process manager, `NetMode-Setup.exe` bundling `NetMode.exe` + `netmode-core.exe`, `windows-wpf-installer` CI job
- [x] **v0.3.1** — Hide to system tray on window close (`X` / `Alt+F4`) with a one-time balloon tip; single-click or double-click on the tray icon restores the window; tray `Exit` and Windows session end remain the only exits that stop the engine and restore the system proxy
- [ ] **v0.4+** — Kernel-mode driver (WFP/TUN) so games and non-proxy-aware apps can be covered, optional
- [x] **v0.4.0 (Android)** — native Kotlin app (`android/`) for Android 10+: `NetModeVpnService` (`VpnService` + `setHttpProxy`, Android 14+ `specialUse` foreground service) + the same Go core bound with **`gomobile bind`**, matching mobile UI (Welcome screen, signature line, Connect circle, mode pill, timer, menu sheet with settings, update check and Reset Welcome Screen), build workflow `android-build.yml`

---

## License

[MIT](LICENSE) © 2026 anormal-kim
