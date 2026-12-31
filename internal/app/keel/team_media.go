package keeldesktop

import (
	"fmt"
	"image"
	"os"
	"path/filepath"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/app/teamui"
)

func (a *app) teamMedia(refs []string) el.Element {
	if a.team.openMedia != nil {
		return teamui.MediaLinks(refs, a.team.openMedia)
	}
	return teamui.MediaLinks(refs, a.openTeamMedia)
}
func (a *app) openTeamMedia(ref string) {
	a.team.media.Open(ref, a.backend.service.TeamMedia, func(name string, img image.Image) {
		p := &attachmentImagePreview{dialog: kit.Dialog(name).CloseButton(true), image: kit.Image(img, name), natural: img.Bounds().Size(), name: name}
		p.dialog.SetValue(true)
		a.conversation.markdownPreview = p
	}, a.saveTeamMedia)
}
func (a *app) saveTeamMedia(name string, data []byte) {
	window.ChooseFiles(window.FileDialogOptions{Title: "保存到文件夹", Directory: true}, func(r window.FileDialogResult) {
		err := r.Err
		if err == nil && len(r.Paths) > 0 {
			f, e := os.OpenFile(filepath.Join(r.Paths[0], filepath.Base(name)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			err = e
			if err == nil {
				_, err = f.Write(data)
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					_ = os.Remove(f.Name())
				}
			}
		}
		core.UpdateIf(func() bool {
			if a.closed {
				return false
			}
			a.team.media.Close()
			if err != nil {
				a.team.err = err.Error()
			}
			return true
		})
	})
}

// Keep the picker bound to the original draft even when the user navigates
// to another task while the native file chooser is open. nil means clear.
func (a *app) teamAttachmentControls(cx *el.Context, controls *el.DivEl, id string, count int, sending *bool, change func([]string)) {
	controls.Child(iconAction(cx, id, "添加附件", "paperclip", func() {
		window.ChooseFiles(window.FileDialogOptions{Title: "选择团队附件", Multiple: true}, func(r window.FileDialogResult) {
			core.UpdateIf(func() bool {
				if a.closed || *sending || r.Err != nil || len(r.Paths) == 0 {
					return false
				}
				change(r.Paths)
				return true
			})
		})
	}, *sending))
	if count > 0 {
		controls.Child(teamActionBtn(fmt.Sprintf("%d 个附件 · 清空", count), func() {
			if !*sending {
				change(nil)
			}
		}, false).Render(cx))
	}
}
