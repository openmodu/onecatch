package keeldesktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWaylandPasteTextAndRichFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if _, ok := waylandClipboardData(); ok {
		t.Fatal("expected native fallback without wl-paste")
	}
	const stub = `#!/bin/sh
if [ "$1" = "--list-types" ]; then
 printf '%s\n' "$TYPES"
 exit 0
fi
[ "$1" = "--no-newline" ] && [ "$2" = "--type" ] || exit 2
case "$3" in
 image/png) printf '\211PNG\000\012'; exit 0;;
 "text/plain;charset=utf8") ;;
 *) exit 2;;
esac
printf '  中文 hello\n第二行  '
`
	if err := os.WriteFile(filepath.Join(dir, "wl-paste"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TYPES", "text/plain;charset=utf8\nUTF8_STRING\ntext/plain")
	if data, ok := waylandClipboardData(); !ok || data.Text != "  中文 hello\n第二行  " {
		t.Fatalf("paste %q, ok=%v", data.Text, ok)
	}
	for _, types := range []string{"image/png", "image/jpeg\nimage/png\ntext/plain;charset=utf8"} {
		t.Setenv("TYPES", types)
		data, ok := waylandClipboardData()
		if !ok || len(data.Images) != 1 || data.Images[0].MIME != "image/png" || string(data.Images[0].Data) != "\x89PNG\x00\n" {
			t.Fatalf("types %q: image lost or modified: %+v", types, data)
		}
		if (data.Text != "") != (types != "image/png") {
			t.Fatalf("types %q: unexpected text %q", types, data.Text)
		}
	}
	for _, mime := range []string{"text/uri-list", "x-special/gnome-copied-files", "image/jpeg"} {
		t.Setenv("TYPES", "text/plain;charset=utf8\n"+mime)
		if _, ok := waylandClipboardData(); ok {
			t.Errorf("lost %s attachment", mime)
		}
	}
}
