package keeldesktop

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyike/keel/ui/core"
)

// The compositor's data-control selection is independent of the data device
// used by Keel, which can report an empty selection even for a PNG screenshot.
func waylandClipboardData() (core.ClipboardData, bool) {
	path, err := exec.LookPath("wl-paste")
	if err != nil {
		return core.ClipboardData{}, false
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
		return core.ClipboardData{}, false
	}
	var plain, imageType string
	for _, mime := range strings.Split(string(types), "\n") {
		switch strings.ToLower(mime) {
		case "image/png", "image/jpeg", "image/tiff", "image/bmp", "image/webp", "image/gif":
			if imageType == "" || strings.EqualFold(mime, "image/png") {
				imageType = mime
			}
		case "text/uri-list", "x-special/gnome-copied-files":
			// Preserve file references even if a preview is also offered.
			return core.ClipboardData{}, false
		case "text/plain;charset=utf-8", "text/plain;charset=utf8", "text/plain", "utf8_string":
			if plain == "" {
				plain = mime
			}
		}
	}
	var result core.ClipboardData
	if imageType != "" {
		data, ok := read(attachmentSize, "--no-newline", "--type", imageType)
		if !ok || len(data) == 0 {
			return core.ClipboardData{}, false
		}
		result.Images = []core.ClipboardImage{{MIME: strings.ToLower(imageType), Data: data}}
	}
	if plain != "" {
		data, ok := read(16<<20, "--no-newline", "--type", plain)
		if ok && utf8.Valid(data) {
			result.Text = string(data)
		}
	}
	return result, len(result.Images) > 0 || result.Text != ""
}
