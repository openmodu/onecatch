package keeldesktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWaylandPasteTextAndRichFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if _, ok := waylandClipboardText(); ok {
		t.Fatal("expected native fallback without wl-paste")
	}
	const stub = `#!/bin/sh
if [ "$1" = "--list-types" ]; then
 printf '%s\n' "$TYPES"
 exit 0
fi
[ "$1" = "--no-newline" ] && [ "$2" = "--type" ] && [ "$3" = "text/plain;charset=utf8" ] || exit 2
printf '  中文 hello\n第二行  '
`
	if err := os.WriteFile(filepath.Join(dir, "wl-paste"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TYPES", "text/plain;charset=utf8\nUTF8_STRING\ntext/plain")
	if text, ok := waylandClipboardText(); !ok || text != "  中文 hello\n第二行  " {
		t.Fatalf("paste %q, ok=%v", text, ok)
	}
	for _, mime := range []string{"image/png", "text/uri-list", "x-special/gnome-copied-files"} {
		t.Setenv("TYPES", "text/plain;charset=utf8\n"+mime)
		if _, ok := waylandClipboardText(); ok {
			t.Errorf("lost %s attachment", mime)
		}
	}
}
