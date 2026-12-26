package agentrun

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Older servers may return only inline image bytes. Store these privately
// outside the project rather than duplicating base64 in every event snapshot.
func cacheAgentImage(encoded string) (string, error) {
	if strings.HasPrefix(encoded, "data:image/") {
		_, encoded, _ = strings.Cut(encoded, ";base64,")
	}
	const limit = 16 << 20
	if len(encoded) > base64.StdEncoding.EncodedLen(limit) {
		return "", fmt.Errorf("Agent 图片超过 16 MiB")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > limit {
		return "", fmt.Errorf("Agent 图片数据无效")
	}
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif"}[http.DetectContentType(data)]
	if ext == "" {
		return "", fmt.Errorf("不支持的 Agent 图片格式")
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "onecatch", "agent-images")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "image-*"+ext)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func emitAgentImagePath(path, label string, at time.Time, sink Sink) {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	src := (&url.URL{Scheme: "file", Path: path}).String()
	sink(Event{Kind: KindMessage, Text: "![" + label + "](<" + src + ">)", At: at})
}

type promptImage struct{ mime, data string }

func readPromptImage(path string) (promptImage, error) {
	f, err := os.Open(path)
	if err != nil {
		return promptImage{}, err
	}
	defer f.Close()
	const limit = 20 << 20
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return promptImage{}, fmt.Errorf("图片不可读取或超过 20 MiB：%s", filepath.Base(path))
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit {
		return promptImage{}, fmt.Errorf("无法读取图片：%s", filepath.Base(path))
	}
	mime := http.DetectContentType(b)
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return promptImage{mime, base64.StdEncoding.EncodeToString(b)}, nil
	}
	return promptImage{}, fmt.Errorf("不支持的图片格式：%s", filepath.Base(path))
}

func imagePromptBlocks(text string, paths []string, mimeKey string) ([]map[string]string, error) {
	blocks := []map[string]string{{"type": "text", "text": text}}
	for _, path := range paths {
		img, err := readPromptImage(path)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, map[string]string{"type": "image", mimeKey: img.mime, "data": img.data})
	}
	return blocks, nil
}

func imagePathPrompt(prompt string, paths []string) string {
	if len(paths) == 0 {
		return prompt
	}
	return prompt + "\nAttachments:\n- " + strings.Join(paths, "\n- ")
}

func emitInlineImage(data string, at time.Time, sink Sink) {
	path, err := cacheAgentImage(data)
	if err != nil {
		sink(Event{Kind: KindToolResult, Failed: true, Text: err.Error(), At: at})
		return
	}
	emitAgentImagePath(path, "返回的图片", at, sink)
}

// ACP tool results wrap content blocks. Claude uses source.data and Pi
// uses direct image blocks. Do not interpret arbitrary strings as paths.
func emitImageBlocks(raw json.RawMessage, at time.Time, sink Sink) bool {
	if !bytes.Contains(raw, []byte(`"image"`)) && !bytes.Contains(raw, []byte(`"blob"`)) {
		return false
	}
	if raw[0] == '[' {
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) != nil {
			return false
		}
		found := false
		for _, part := range list {
			if emitImageBlocks(part, at, sink) {
				found = true
			}
		}
		return found
	}
	var block struct {
		Type, Data string
		Source     struct{ Type, Data string }
		Resource   struct{ MimeType, Blob string }
		Content    json.RawMessage
	}
	if json.Unmarshal(raw, &block) != nil {
		return false
	}
	switch block.Type {
	case "content", "tool_result", "":
		return emitImageBlocks(block.Content, at, sink)
	case "resource":
		if strings.HasPrefix(block.Resource.MimeType, "image/") {
			block.Data = block.Resource.Blob
		}
	case "image":
		if block.Source.Type == "base64" {
			block.Data = block.Source.Data
		}
	default:
		return false
	}
	if block.Data == "" {
		return false
	}
	emitInlineImage(block.Data, at, sink)
	return true
}
