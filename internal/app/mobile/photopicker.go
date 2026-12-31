package mobile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func platformClipboardReader(_ *window.Window) core.ClipboardReader {
	return nil
}

func pickPlatformImages(_ *window.Window, maxCount int, done func([]pickedImage, string)) {
	if maxCount <= 0 {
		done(nil, "")
		return
	}
	window.ChooseFiles(window.FileDialogOptions{
		Title:    "选择图片或视频",
		Multiple: maxCount > 1,
		Filters: []window.FileDialogFilter{{
			Name:       "图片与视频",
			Extensions: []string{"png", "jpg", "jpeg", "webp", "gif", "mp4", "mov", "m4v", "webm", "mkv", "3gp", "avi", "ogv"},
		}},
	}, func(res window.FileDialogResult) {
		if res.Err != nil {
			if errors.Is(res.Err, window.ErrFileDialogUnsupported) {
				done(nil, "当前环境不支持打开媒体选择器")
				return
			}
			done(nil, "打开系统相册失败")
			return
		}
		if len(res.Paths) == 0 {
			done(nil, "")
			return
		}
		var out []pickedImage
		errMsg := ""
		for _, path := range res.Paths {
			if strings.HasPrefix(filepath.Base(path), "keel-photo-") {
				defer os.Remove(path)
			}
			if len(out) >= maxCount {
				continue
			}
			info, statErr := os.Stat(path)
			if statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				errMsg = "读取所选文件失败"
				continue
			}
			if info.Size() > worker.MaxSharedVideoBytes {
				errMsg = "附件超过 50MB 限制"
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil || len(data) == 0 {
				errMsg = "读取所选文件失败"
				continue
			}
			mime := worker.DetectMediaMIME(data, path)
			if !worker.IsSupportedUploadMedia(mime) {
				errMsg = "仅支持 PNG、JPEG、WEBP、GIF 图片或 MP4、MOV、WEBM、MKV 视频"
				continue
			}
			if len(data) > worker.MaxMediaBytesForMIME(mime) {
				if worker.IsVideoMIME(mime) {
					errMsg = "视频超过 50MB 限制"
				} else {
					errMsg = "图片超过 20MB 限制"
				}
				continue
			}
			out = append(out, pickedImage{
				Name:     filepath.Base(path),
				MIMEType: mime,
				Data:     data,
			})
		}
		if len(out) > 0 {
			errMsg = ""
		}
		done(out, errMsg)
	})
}
