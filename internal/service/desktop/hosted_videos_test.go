package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmodu/onecatch/internal/service/worker"
)

func TestHostedStageUploadedVideosAndDefaultPrompt(t *testing.T) {
	h := &hostedRuns{}
	mp4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00}
	mov := []byte{0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p', 'q', 't', ' ', ' ', 0x00, 0x00, 0x00, 0x00}

	paths, cleanup, err := h.stageUploadedImages([]worker.UploadedImage{
		{Name: "demo.mp4", MIMEType: "video/mp4", Data: mp4},
		{Name: "recording", MIMEType: "video/quicktime", Data: mov},
	})
	if err != nil {
		t.Fatalf("stageUploadedImages(videos) failed: %v", err)
	}
	defer cleanup()
	if len(paths) != 2 {
		t.Fatalf("staged paths = %v, want 2", paths)
	}
	if filepath.Ext(paths[0]) != ".mp4" || filepath.Ext(paths[1]) != ".mov" {
		t.Fatalf("unexpected staged extensions: %v", paths)
	}
	if got, err := os.ReadFile(paths[0]); err != nil || len(got) != len(mp4) {
		t.Fatalf("staged mp4 unreadable: len=%d err=%v", len(got), err)
	}

	if got := defaultUploadPrompt([]worker.UploadedImage{{Name: "demo.mp4", Data: mp4}}); got != "请查看附件视频" {
		t.Fatalf("defaultUploadPrompt(video) = %q, want 请查看附件视频", got)
	}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	if got := defaultUploadPrompt([]worker.UploadedImage{{Name: "shot.png", Data: pngBytes}, {Name: "demo.mp4", Data: mp4}}); got != "请查看附件" {
		t.Fatalf("defaultUploadPrompt(mixed) = %q, want 请查看附件", got)
	}

	if _, _, err := h.stageUploadedImages([]worker.UploadedImage{{Name: "fake.mp4", Data: []byte("plain text")}}); err == nil {
		t.Fatal("expected disguised plain text mp4 to be rejected")
	}

	if attachmentSizeLimit("clip.mp4") != maxVideoAttachmentSize {
		t.Fatalf("video size limit = %d, want %d", attachmentSizeLimit("clip.mp4"), maxVideoAttachmentSize)
	}
	if attachmentSizeLimit("notes.txt") != maxAttachmentSize {
		t.Fatalf("text size limit = %d, want %d", attachmentSizeLimit("notes.txt"), maxAttachmentSize)
	}

	// Verify cleanup deletes the temp dir.
	dir := filepath.Dir(paths[0])
	cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("cleanup did not remove %s (err=%v)", dir, err)
	}

	_ = strings.TrimSpace("")
}
