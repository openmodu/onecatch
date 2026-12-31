package worker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTeamImagesValidateBothEnds(t *testing.T) {
	base := t.TempDir()
	source := filepath.Join(t.TempDir(), "private-name.png")
	const png = "\x89PNG\r\n\x1a\nfixture"
	if err := os.WriteFile(source, []byte(png), 0600); err != nil {
		t.Fatal(err)
	}
	images, err := TeamImages([]string{source})
	if err != nil || len(images) != 1 || images[0].Name != "" || images[0].MIMEType != "image/png" {
		t.Fatalf("unexpected upload %+v %v", images, err)
	}
	images[0].Name, images[0].MIMEType = "../../outside.jpg", "image/jpeg"
	paths, cleanup, err := StageTeamImages(images, base)
	if err != nil || len(paths) != 1 || filepath.Dir(filepath.Dir(paths[0])) != base || filepath.Base(paths[0]) != "image-1.png" {
		t.Fatalf("unsafe filename %q %v", paths, err)
	}
	if data, err := os.ReadFile(paths[0]); err != nil || string(data) != png {
		t.Fatalf("invalid image %v", err)
	}
	cleanup()
	for _, input := range [][]UploadedImage{
		append(images, UploadedImage{MIMEType: "image/png", Data: []byte("bad")}),
		make([]UploadedImage, 9),
		{images[0], {Data: make([]byte, MaxSharedImageBytes)}},
	} {
		if _, release, err := StageTeamImages(input, base); err == nil {
			release()
			t.Fatal("invalid payload accepted")
		}
	}
	if files, err := os.ReadDir(base); err != nil || len(files) != 0 {
		t.Fatalf("leaked files %+v %v", files, err)
	}
	link := source + ".link"
	if err := os.Symlink(source, link); err == nil {
		if _, err := TeamImages([]string{link}); err == nil {
			t.Fatal("symlink accepted")
		}
	}
	if err := os.Truncate(source, MaxSharedImageBytes+1); err != nil {
		t.Fatal(err)
	}
	for _, input := range [][]string{{base}, {source}, make([]string, 9)} {
		if _, err := TeamImages(input); err == nil {
			t.Fatal("invalid sender file accepted")
		}
	}
}

func TestTeamVideoTransfer(t *testing.T) {
	const mp4 = "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"
	path := filepath.Join(t.TempDir(), "recording.mp4")
	if err := os.WriteFile(path, []byte(mp4), 0600); err != nil {
		t.Fatal(err)
	}
	imgs, err := TeamImages([]string{path})
	if err != nil || len(imgs) != 1 || imgs[0].Name != "" || imgs[0].MIMEType != "video/mp4" {
		t.Fatalf("unexpected recording %+v %v", imgs, err)
	}
	imgs[0].Name = "../../recording.mov"
	base := t.TempDir()
	paths, cleanup, err := StageTeamImages(imgs, base)
	defer cleanup()
	if err != nil || len(paths) != 1 || filepath.Base(paths[0]) != "video-1.mp4" || filepath.Dir(filepath.Dir(paths[0])) != base {
		t.Fatalf("unsafe recording %v %v", paths, err)
	}
	if data, err := os.ReadFile(paths[0]); err != nil || string(data) != mp4 {
		t.Fatalf("missing recording %v", err)
	}
	if _, err := teamMediaType([]byte(mp4), path, len(mp4)-1); err == nil {
		t.Fatal("ignored total size limit")
	}
	imgs[0].Data = []byte("invalid")
	if _, release, err := StageTeamImages(imgs, base); err == nil {
		release()
		t.Fatal("forged MP4 accepted")
	}
	if err := os.Truncate(path, MaxSharedVideoBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := TeamImages([]string{path}); err == nil {
		t.Fatal("oversized recording accepted")
	}
}
