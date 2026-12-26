package keeldesktop

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

// The compositor's data-control selection is independent of the data device
// used by Keel. Only use it for text, leaving attachments to the rich reader.
func waylandClipboardText() (string, bool) {
	path, err := exec.LookPath("wl-paste")
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	read := func(limit int64, args ...string) ([]byte, bool) {
		cmd := exec.CommandContext(ctx, path, args...)
		stdout, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			return nil, false
		}
		data, err := io.ReadAll(io.LimitReader(stdout, limit+1))
		if err != nil || int64(len(data)) > limit {
			cancel()
		}
		return data, cmd.Wait() == nil && ctx.Err() == nil && err == nil
	}
	types, ok := read(64<<10, "--list-types")
	if !ok {
		return "", false
	}
	var plain string
	for _, mime := range strings.Split(string(types), "\n") {
		switch strings.ToLower(mime) {
		case "text/uri-list", "x-special/gnome-copied-files", "image/png", "image/jpeg", "image/tiff", "image/bmp", "image/webp":
			return "", false
		case "text/plain;charset=utf-8", "text/plain;charset=utf8", "text/plain", "utf8_string":
			if plain == "" {
				plain = mime
			}
		}
	}
	if plain == "" {
		return "", false
	}
	data, ok := read(16<<20, "--no-newline", "--type", plain)
	if !ok || len(data) == 0 || !utf8.Valid(data) {
		return "", false
	}
	return string(data), true
}
