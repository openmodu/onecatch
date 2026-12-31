package worker

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Leave enough room for the JSON envelope and base64 in MaxMediaUploadBodyBytes.
const maxTeamMediaBytes = MaxSharedVideoBytes + MaxSharedImageBytes

func teamMediaType(data []byte, name string, remaining int) (string, error) {
	mime := DetectMediaMIME(data, name)
	if !IsSupportedUploadMedia(mime) || MediaExtension(mime) == "" {
		return "", errors.New("附件必须是支持的图片或视频")
	}
	if len(data) > MaxMediaBytesForMIME(mime) || len(data) > remaining {
		return "", errors.New("图片最大 20 MiB，视频最大 50 MiB，附件合计最大 70 MiB")
	}
	return mime, nil
}

// Only transfer file contents. Sender paths and user-supplied filenames
// must never select a path on a different device.
func TeamImages(paths []string) ([]UploadedImage, error) {
	if len(paths) > 8 {
		return nil, errors.New("最多可添加 8 个附件")
	}
	var out []UploadedImage
	remaining := maxTeamMediaBytes
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > int64(min(remaining, MaxSharedVideoBytes)) {
			return nil, errors.New("请选择普通图片或视频文件，单个文件不超过 50 MiB，合计不超过 70 MiB")
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(min(remaining, MaxSharedVideoBytes))+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		mime, err := teamMediaType(data, path, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= len(data)
		out = append(out, UploadedImage{Data: data, MIMEType: mime})
	}
	return out, nil
}

func StageTeamImages(images []UploadedImage, base string) ([]string, func(), error) {
	nothingToClean := func() {}
	if len(images) == 0 {
		return nil, nothingToClean, nil
	}
	if len(images) > 8 {
		return nil, nothingToClean, errors.New("最多可添加 8 个附件")
	}
	dir, err := os.MkdirTemp(base, "onecatch-team-")
	if err != nil {
		return nil, nothingToClean, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	remaining := maxTeamMediaBytes
	var paths []string
	for i, img := range images {
		// Only use a known extension as a hint for ambiguous containers. Always
		// check the bytes, and generate the output filename on the receiving host.
		mime, err := teamMediaType(img.Data, MediaExtension(img.MIMEType), remaining)
		if err != nil {
			cleanup()
			return nil, nothingToClean, err
		}
		remaining -= len(img.Data)
		kind := "image"
		if IsVideoMIME(mime) {
			kind = "video"
		}
		p := filepath.Join(dir, fmt.Sprintf("%s-%d%s", kind, i+1, MediaExtension(mime)))
		if err := os.WriteFile(p, img.Data, 0600); err != nil {
			cleanup()
			return nil, nothingToClean, err
		}
		paths = append(paths, p)
	}
	return paths, cleanup, nil
}
