#!/bin/sh
# Install the iOS keyboard adapter into a disposable module copy.
set -eu
dest=$1
src=$(GOWORK=off go list -m -f '{{.Dir}}' github.com/dyike/keel)
cp -R "$src" "$dest"
chmod -R u+w "$dest"
patch -s -d "$dest" -p1 < build/keel/ios-input.patch
for ext in go m; do
    cp "build/keel/keyboard_ios.$ext.in" "$dest/gio/app/keyboard_ios.$ext"
done
