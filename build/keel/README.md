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
