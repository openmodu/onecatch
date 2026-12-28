#!/bin/sh
# Temporary Android IME fix for Keel v0.6.10. Never edit the shared module cache.
set -eu
cd "$(dirname "$0")/../.."
export GOWORK=off
src=$(go list -m -f '{{.Dir}}' github.com/dyike/keel)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp -R "$src" "$tmp/keel"
chmod -R u+w "$tmp/keel"
patch -s -d "$tmp/keel" -p1 < build/keel/android-backspace.patch
root=$PWD
(cd "$tmp" && go work init "$root")
export GOWORK="$tmp/go.work"
go work edit -replace="github.com/dyike/keel=$tmp/keel"
if [ "${1:-}" = test ]; then
    go test github.com/dyike/keel/gio/app -run '^TestAndroidBackspaceConnection$' -count=1
else
    go tool keel build -target android -arch arm64 "$@"
fi
