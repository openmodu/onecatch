package worker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

const (
	MaxSharedImageBytes     = 20 << 20
	MaxSharedVideoBytes     = 50 << 20
	MaxMediaUploadBodyBytes = 96 << 20
)

// Optional capability so workers without a desktop history remain compatible.
type SharedImages interface {
	ReadImage(ctx context.Context, runID, path string) ([]byte, string, error)
}

func (s *Server) sharedImage(w http.ResponseWriter, r *http.Request) {
	images, ok := s.sharedRuns.(SharedImages)
	if !ok {
		writeError(w, http.StatusNotImplemented, "images_unavailable", "this worker does not share images")
		return
	}
	data, mimeType, err := images.ReadImage(r.Context(), r.PathValue("runID"), r.URL.Query().Get("path"))
	if err != nil {
		var remoteErr RemoteError
		if errors.As(err, &remoteErr) && remoteErr.Code != "" {
			writeError(w, http.StatusNotFound, remoteErr.Code, remoteErr.Message)
			return
		}
		writeError(w, http.StatusNotFound, "image_unavailable", "image is unavailable in this conversation")
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (c *Client) SharedImage(ctx context.Context, config Config, runID, path string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, controlRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint(config, "/v1/shared-runs/"+url.PathEscape(runID)+"/image?path="+url.QueryEscape(path)), nil)
	if err != nil {
		return nil, "", err
	}
	request.Header.Set("Authorization", "Bearer "+config.Token)
	client, err := c.httpClient(config)
	if err != nil {
		return nil, "", err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, "", decodeRemoteError(response)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxSharedImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	mimeType := http.DetectContentType(data)
	if len(data) == 0 || len(data) > MaxSharedImageBytes || !IsPreviewImage(mimeType) {
		return nil, "", fmt.Errorf("invalid image response")
	}
	return data, mimeType, nil
}

func IsPreviewImage(mimeType string) bool {
	switch mimeType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

func IsVideoMIME(mimeType string) bool {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "video/mp4", "video/quicktime", "video/webm", "video/x-matroska", "video/3gpp", "video/ogg", "video/x-msvideo", "video/avi":
		return true
	}
	return false
}

func IsSupportedUploadMedia(mimeType string) bool {
	return IsPreviewImage(mimeType) || IsVideoMIME(mimeType)
}

func IsVideoExt(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".3gp", ".avi", ".ogv":
		return true
	}
	return false
}

func MaxMediaBytesForMIME(mimeType string) int {
	if IsVideoMIME(mimeType) {
		return MaxSharedVideoBytes
	}
	return MaxSharedImageBytes
}

func MediaExtension(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "video/mp4":
		return ".mp4"
	case "video/quicktime":
		return ".mov"
	case "video/webm":
		return ".webm"
	case "video/x-matroska":
		return ".mkv"
	case "video/3gpp":
		return ".3gp"
	case "video/ogg":
		return ".ogv"
	case "video/x-msvideo", "video/avi":
		return ".avi"
	default:
		return ""
	}
}

// DetectMediaMIME sniffs image and video formats from file magic bytes, using
// filename only to disambiguate shared containers (e.g. WebM vs Matroska, or
// QuickTime vs MP4 ISO-BMFF). Never trusts an arbitrary extension alone.
func DetectMediaMIME(data []byte, filename string) string {
	if len(data) == 0 {
		return ""
	}
	detected := http.DetectContentType(data)
	if IsPreviewImage(detected) {
		return detected
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))

	// ISO Base Media File Format: 4-byte box size + "ftyp" + 4-byte major brand.
	if len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")) {
		brand := string(data[8:12])
		switch brand {
		// Still-image and audio-only ISO-BMFF brands must not be treated as video.
		case "heic", "heix", "hevc", "hevx", "mif1", "msf1", "avif", "avis", "M4A ", "M4B ", "M4P ":
			return detected
		case "qt  ":
			return "video/quicktime"
		case "3gp4", "3gp5", "3gp6", "3gp7", "3g2a", "3g2b", "3g2c":
			return "video/3gpp"
		case "mp41", "mp42", "isom", "iso2", "iso4", "iso5", "iso6", "avc1", "hev1", "hvc1", "M4V ", "mp71", "MSNV", "dash":
			if ext == ".mov" {
				return "video/quicktime"
			}
			return "video/mp4"
		default:
			if ext == ".mov" {
				return "video/quicktime"
			}
			if ext == ".mp4" || ext == ".m4v" {
				return "video/mp4"
			}
			if ext == ".3gp" {
				return "video/3gpp"
			}
		}
	}

	// EBML container shared by WebM and Matroska (.mkv).
	if len(data) >= 4 && data[0] == 0x1a && data[1] == 0x45 && data[2] == 0xdf && data[3] == 0xa3 {
		if ext == ".mkv" {
			return "video/x-matroska"
		}
		return "video/webm"
	}

	// RIFF AVI container.
	if len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("AVI ")) {
		return "video/x-msvideo"
	}

	// Ogg container with explicit video extension (.ogv).
	if len(data) >= 4 && bytes.Equal(data[0:4], []byte("OggS")) && ext == ".ogv" {
		return "video/ogg"
	}

	if detected == "video/avi" {
		return "video/x-msvideo"
	}
	if IsVideoMIME(detected) {
		return detected
	}
	return detected
}
