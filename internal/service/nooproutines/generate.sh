#!/bin/sh
# Usage: sh generate.sh /path/to/huacnlee/noop
set -eu
ref=e58cbdf130dfb0d5e63db6e87ff0f2d2f0f5b2b8
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git -C "$1" archive "$ref" backend src/state | tar -x -C "$tmp"
src="$tmp/backend/src"
# Export the upstream scheduler without invoking the CLI or starting its daemon.
sed -e 's/^function runRoutines/export function runRoutines/' -e '/^if (import.meta.main)/d' "$src/cli.ts" > "$src/scheduler.ts"
sed 's/^const routineDesc/export const routineDesc/' "$src/server.ts" > "$tmp/server"
mv "$tmp/server" "$src/server.ts"
cp adapter.ts "$src/"
out="$PWD/routines.js"
(cd "$tmp" && bun build backend/src/adapter.ts --target=bun --outfile="$out")
cp -R "$tmp/backend/templates" .
