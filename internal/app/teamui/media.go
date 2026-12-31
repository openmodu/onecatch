package teamui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
)

// Load only on a tap. Keep at most one original attachment for the dialog.
// Image previews use each client's existing zoom and pan implementation.
type Media struct {
	dialog *kit.DialogView
	cancel context.CancelFunc
}
type FetchMedia func(context.Context, string) ([]byte, error)

func (m *Media) Close() {
	if m.cancel != nil {
		m.cancel()
	}
	*m = Media{}
}
func (m *Media) Render(cx *el.Context) el.Element {
	if m.dialog == nil {
		return nil
	}
	return m.dialog.Render(cx)
}
func (m *Media) Open(ref string, get FetchMedia, preview func(string, image.Image), save func(string, []byte)) {
	m.Close()
	name := path.Base(ref)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	m.cancel = cancel
	d := kit.Dialog(name).CloseButton(true).Width(540)
	m.dialog = d
	d.OnClose(func() {
		if m.dialog == d {
			m.Close()
		}
	})
	d.Body(el.ViewFunc(func(cx *el.Context) el.Element { return el.Text("正在读取附件…") }))
	d.SetValue(true)
	go func() {
		defer cancel()
		data, err := get(ctx, ref)
		var img image.Image
		var text string
		if err == nil {
			if cfg, _, e := image.DecodeConfig(bytes.NewReader(data)); e == nil {
				if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 32000000/cfg.Height {
					err = errors.New("图片尺寸过大，无法预览")
				} else {
					img, err = core.DecodeImageBytes(data)
				}
			} else if len(data) <= 1<<20 && utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
				text = string(data)
			} else {
				text = fmt.Sprintf("此文件无法直接预览 · %.1f KiB", float64(len(data))/1024)
			}
		}
		if err != nil {
			text = err.Error()
		}
		core.UpdateIf(func() bool {
			if m.dialog != d {
				return false
			}
			if img != nil {
				m.Close()
				preview(name, img)
				return true
			}
			d.Body(el.ViewFunc(func(cx *el.Context) el.Element {
				_, h := cx.ViewportSize()
				body := el.Div().Gap(10).Child(el.Div().MaxH(el.Dp(h * .55)).ScrollY().Child(el.Text(text).Selectable().TextSize(14).LineHeight(1.5)))
				if save != nil && len(data) > 0 {
					body.Child(kit.Button("保存附件", func() { save(name, data) }).Render(cx))
				}
				return body
			}))
			return true
		})
	}()
}

func MediaLinks(refs []string, open func(string)) el.Element {
	if len(refs) == 0 {
		return nil
	}
	col := el.Div().Gap(5)
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "/media/") {
			continue
		}
		col.Child(el.Div().Name("查看附件 " + path.Base(ref)).MinH(el.Dp(40)).Justify(el.Center).Px(10).Rounded(8).Bg(theme.Subtle).OnClick(func() { open(ref) }).Child(el.Text("附件  ·  " + path.Base(ref)).TextColor(theme.PrimaryText).Medium().TextSize(13).MaxLines(2)))
	}
	return col
}
