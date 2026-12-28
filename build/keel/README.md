# Native desktop builds

Keel v0.6.10 and its Gio/typesetting forks are pinned to remote modules in `go.mod`. Desktop builds use no local checkout or backport patches.

- Run: `go run ./cmd/app`
- Compact executable: `go build -trimpath -ldflags='-s -w' -o bin/onecatch ./cmd/app`
- Release package: `node build/scripts/package-keel.mjs`
- Verify: `go test ./...`

`appicon.png` is the source icon used by the native packager. `keel.json` defines the application identity. The packaging script temporarily injects release metadata from CHANGELOG and restores the source config after building.

## Android development APK

Run `sh build/keel/android.sh` from the repository root. The script copies the pinned Keel module into a temporary Go workspace, applies `android-backspace.patch` and builds the ARM64 APK. It leaves the module cache and project dependencies unchanged. Run `sh build/keel/android.sh test` to verify the IME restart decision. Keel v0.6.10 itself does not contain this change.

For device testing, hold backspace in both the task and reply fields with Chinese, emoji and multiple lines. Verify repeated deletion, immediate stop on release and preservation of text after the caret. Check a single tap and composition separately.

## iPad and iPhone development builds

Sign in to Xcode, pair the device, enable Developer Mode and unlock it. Use the
physical device UDID from `xcrun devicectl list devices` and your Apple team ID.

```sh
IOS_TEAM=<team-id> IOS_DEVICE=<device-udid> sh build/keel/ios.sh
```

Replace both placeholders before running. Xcode can register the device and
provision a development bundle ID ending in `.dev.<team-id>` using a temporary
target. Keel builds the actual app in `dist/ios/onecatch-keel.ipa`. The script
verifies its signature, installs it and launches it on the selected device.
Run it again when the development profile expires.

The device script applies `ios-input.patch` to a temporary copy of Keel
v0.6.10. A UIKit text view handles keyboard composition and forwards committed
text and backspace to Gio. This applies to all iOS fields built by the script.
A plain `go tool keel build -target ios` uses the unmodified dependency.

For a device check, open a conversation in both orientations, type `ab1`,
delete the digit, select 中 from the Chinese keyboard, then enter a newline
and `123`. Check for `ab中` and `123` on separate lines with no duplicate
pinyin. Dismiss and reopen the keyboard and verify editing still works.
