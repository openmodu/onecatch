package agentrun

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Keep image payloads out of the transcript and the model's final text.
// The desktop Markdown renderer already loads file URLs and supports previews.
func (s *codexAppState) emitCodexImage(item codexAppItem, at time.Time, sink Sink) {
	label, path := "生成的图片", item.SavedPath
	if item.Type == "imageView" {
		if s.remote || item.Path == "" {
			return
		}
		label, path = "查看的图片", item.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(s.workspace, path)
		}
	}
	if item.Status == "failed" || item.Status == "cancelled" {
		sink(Event{Kind: KindToolResult, Failed: true, Text: "图片生成失败或已取消", At: at})
		return
	}
	if !filepath.IsAbs(path) {
		var encoded string
		if json.Unmarshal(item.Result, &encoded) == nil && encoded != "" {
			var err error
			path, err = cacheAgentImage(encoded)
			if err != nil {
				sink(Event{Kind: KindToolResult, Failed: true, Text: err.Error(), At: at})
				return
			}
		} else {
			if item.FileID != "" {
				sink(Event{Kind: KindMessage, Text: "Codex 仅返回了图片文件 ID，暂无本地预览。", At: at})
			}
			return
		}
	}
	emitAgentImagePath(path, label, at, sink)
}

// MCP and dynamic tools use different image block formats. Only decode
// embedded bytes, never treat a tool-supplied URL as a local file path.
func codexToolImages(item codexAppItem) (string, []string) {
	raw := item.ContentItems
	if item.Type == "mcpToolCall" {
		var result struct{ Content json.RawMessage }
		if json.Unmarshal(item.Result, &result) != nil {
			return "", nil
		}
		raw = result.Content
	}
	var blocks []struct{ Type, Data, ImageURL string }
	if json.Unmarshal(raw, &blocks) != nil {
		return "", nil
	}
	var images []string
	for _, b := range blocks {
		switch b.Type {
		case "image":
			if b.Data != "" {
				images = append(images, b.Data)
			}
		case "inputImage":
			if strings.HasPrefix(b.ImageURL, "data:image/") {
				images = append(images, b.ImageURL)
			}
		}
	}
	if len(images) == 0 {
		return "", nil
	}
	text := traeContentText(raw)
	if text == "" {
		text = fmt.Sprintf("工具返回了 %d 张图片", len(images))
	}
	return text, images
}
