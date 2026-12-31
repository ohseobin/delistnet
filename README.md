# DelistNet

암호화 DNS(1.1.1.1)와 TLS ClientHello 분할을 내 기기에서 실행하는 로컬 프록시입니다. VPN이 아니며 IP 주소를 숨기지 않습니다.

A local proxy running encrypted DNS and TLS ClientHello fragmentation on your device. Not a VPN.

**Download:** https://net.delistapp.com — Windows, macOS, Android, Linux

## Layout
| Path | What |
|---|---|
| `core/` | proxy engine, desktop app (`cmd/app`), CLI (`cmd/delistnet`) |
| `android/` | Android app |
| `docs/` | website |

## Develop
    cd core && go test ./...

Pushing to `main` builds all apps. The release tag is set in `.github/workflows/release.yml`; change it to publish a new version.

The Windows build adds [go-webview2](https://github.com/jchv/go-webview2) in CI.

Contact: hello@delistapp.com · Copyright © 2026 delistapp · Developer: 오서빈
