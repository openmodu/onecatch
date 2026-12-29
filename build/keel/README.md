# Native Keel builds

Keel and its Gio/typesetting forks are pinned in `go.mod`. All desktop and mobile builds use the pinned dependency directly with no local patches.

## Directory layout

- `appicon.png`, `linux.png`, `android.png` — icon assets referenced by `keel.json` and generated/verified by `build/icon`.
- `ios.sh` — helper for signing, installing, and launching on a physical iPhone/iPad.

## Desktop

- Run: `go run ./cmd/app`
- Compact executable: `go build -trimpath -ldflags='-s -w' -o bin/onecatch ./cmd/app`
- Release package: `node build/scripts/package-keel.mjs`
- Verify: `go test ./...`

## Android APK

```sh
go tool keel build -target android -arch arm64
```

## iPad and iPhone

Simulator build (no Xcode project needed):

```sh
go tool keel build -target ios
```

Physical device (auto-fetches a temporary development provisioning profile via Xcode, builds `dist/ios/onecatch-keel.ipa`, installs, and launches):

```sh
IOS_TEAM=<team-id> IOS_DEVICE=<device-udid> sh build/keel/ios.sh
```
