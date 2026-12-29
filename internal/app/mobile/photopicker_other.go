//go:build !android

package mobile

import (
	"net/http"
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
		Title:    "选择图片",
		Multiple: maxCount > 1,
		Filters: []window.FileDialogFilter{{
			Name:       "图片",
			Extensions: []string{"png", "jpg", "jpeg", "webp", "gif"},
		}},
	}, func(res window.FileDialogResult) {
		if res.Err != nil {
			done(nil, "当前环境不支持打开图片选择器")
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
			data, err := os.ReadFile(path)
			if err != nil || len(data) == 0 {
				errMsg = "读取所选图片失败"
				continue
			}
			if len(data) > worker.MaxSharedImageBytes {
				errMsg = "图片超过 10MB 限制"
				continue
			}
			mime := http.DetectContentType(data)
			if !worker.IsPreviewImage(mime) {
				errMsg = "仅支持 PNG、JPEG、WEBP 或 GIF 图片"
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
