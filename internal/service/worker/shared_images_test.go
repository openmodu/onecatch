package worker

import "testing"

func TestDetectMediaMIMEImagesAndVideos(t *testing.T) {
	mp4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00}
	mov := []byte{0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p', 'q', 't', ' ', ' ', 0x00, 0x00, 0x00, 0x00}
	m4v := []byte{0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p', 'M', '4', 'V', ' ', 0x00, 0x00, 0x00, 0x00}
	threeGP := []byte{0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p', '3', 'g', 'p', '4', 0x00, 0x00, 0x00, 0x00}
	ebml := []byte{0x1a, 0x45, 0xdf, 0xa3, 0x9f, 0x42, 0x86, 0x81, 0x01}
	avi := []byte{'R', 'I', 'F', 'F', 0x00, 0x00, 0x00, 0x00, 'A', 'V', 'I', ' ', 'L', 'I', 'S', 'T'}
	ogv := []byte{'O', 'g', 'g', 'S', 0x00, 0x02, 0x00, 0x00}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	heic := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c', 0x00, 0x00, 0x00, 0x00}
	m4a := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'M', '4', 'A', ' ', 0x00, 0x00, 0x00, 0x00}

	cases := []struct {
		name      string
		data      []byte
		filename  string
		wantMIME  string
		wantVideo bool
		wantOK    bool
		wantExt   string
	}{
		{"mp4", mp4, "clip.mp4", "video/mp4", true, true, ".mp4"},
		{"mov qt brand", mov, "screen.mov", "video/quicktime", true, true, ".mov"},
		{"mov with mp4 brand", mp4, "screen.mov", "video/quicktime", true, true, ".mov"},
		{"m4v", m4v, "demo.m4v", "video/mp4", true, true, ".mp4"},
		{"3gp", threeGP, "phone.3gp", "video/3gpp", true, true, ".3gp"},
		{"webm", ebml, "demo.webm", "video/webm", true, true, ".webm"},
		{"mkv", ebml, "demo.mkv", "video/x-matroska", true, true, ".mkv"},
		{"avi", avi, "demo.avi", "video/x-msvideo", true, true, ".avi"},
		{"ogv", ogv, "demo.ogv", "video/ogg", true, true, ".ogv"},
		{"png", pngBytes, "shot.png", "image/png", false, true, ".png"},
		{"heic rejected as video", heic, "photo.heic", "application/octet-stream", false, false, ""},
		{"m4a audio rejected as video", m4a, "voice.m4a", "application/octet-stream", false, false, ""},
		{"plain text disguised as mp4", []byte("not a video file"), "fake.mp4", "text/plain; charset=utf-8", false, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectMediaMIME(tc.data, tc.filename)
			if got != tc.wantMIME {
				t.Fatalf("DetectMediaMIME = %q, want %q", got, tc.wantMIME)
			}
			if IsVideoMIME(got) != tc.wantVideo {
				t.Fatalf("IsVideoMIME(%q) = %v, want %v", got, IsVideoMIME(got), tc.wantVideo)
			}
			if IsSupportedUploadMedia(got) != tc.wantOK {
				t.Fatalf("IsSupportedUploadMedia(%q) = %v, want %v", got, IsSupportedUploadMedia(got), tc.wantOK)
			}
			if MediaExtension(got) != tc.wantExt {
				t.Fatalf("MediaExtension(%q) = %q, want %q", got, MediaExtension(got), tc.wantExt)
			}
		})
	}
	if MaxMediaBytesForMIME("video/mp4") != MaxSharedVideoBytes {
		t.Fatalf("video limit = %d, want %d", MaxMediaBytesForMIME("video/mp4"), MaxSharedVideoBytes)
	}
	if MaxMediaBytesForMIME("image/png") != MaxSharedImageBytes {
		t.Fatalf("image limit = %d, want %d", MaxMediaBytesForMIME("image/png"), MaxSharedImageBytes)
	}
}
