package mobile

import (
	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

// Reserve at least 360dp for the transcript. Use window width, not device
// identity: folding and Android multi-window can change it without navigation.
func sidebarWidth(width float32) float32 {
	if width < 680 {
		return 0
	}
	return min(400, max(320, width*.34))
}

func inboxWidth(cx *el.Context) float32 {
	w, _ := cx.ViewportSize()
	if side := sidebarWidth(w); side > 0 {
		return side
	}
	return w
}

func (a *client) renderWorkspace(cx *el.Context, root *el.DivEl) {
	width, _ := cx.ViewportSize()
	side := sidebarWidth(width)
	if side > 0 && a.detailSlide.active {
		if a.detailSlide.back {
			a.finishBack()
		}
		a.detailSlide = detailSlide{}
	}
	position := a.slidePosition(cx)
	if a.page == inbox || a.detailSlide.active || side > 0 && !a.hideSidebar {
		shift := float32(0)
		if a.detailSlide.active {
			shift = position
		}
		a.inboxLayer(cx, root, shift)
	}
	if side > 0 && (a.page == inbox || !a.hideSidebar) {
		root.Child(el.Div().Absolute().Left(side - 1).Top(0).Bottom(0).W(el.Dp(1)).Bg(ui.seam))
	} else {
		side = 0
	}
	if a.page == inbox {
		if side > 0 {
			welcome := el.Div().Absolute().Left(side).Right(0).Top(0).Bottom(0).Center().Gap(12)
			welcome.Child(el.Div().Size(el.Dp(60)).Rounded(18).Center().Bg(ui.accentSoft).Child(assets.Lucide(cx, "message-square", 26, ui.accentInk)))
			if len(a.host.Runs) > 0 {
				welcome.Child(el.Text("从左侧选择会话").TextSize(navTitleSize).Medium().TextColor(ui.muted))
			}
			if projects := a.orderedProjects(); len(projects) > 0 {
				welcome.Child(primaryButton("新建任务", func() { a.openCompose(projects[0].ID) }, false).Px(24))
			} else {
				welcome.Child(note("请先在电脑端共享项目"))
			}
			root.Child(welcome)
		}
		return
	}
	margin := max(0, (width-side-900)/2)
	detail := el.Div().ID("conversation-page").Absolute().Left(side+margin).Right(margin).Top(0).Bottom(0).Bg(ui.canvas).
		Translate(width*(1-position), 0).Disabled(a.detailSlide.back)
	a.renderConversation(cx, detail)
	root.Child(detail)
}

type replyDraft struct {
	text   string
	images []pendingImage
}

func (a *client) selectSession(r mobile.RunView) {
	if a.page == conversation {
		if (a.busy && !a.opening) || conversationKey(a.run) == conversationKey(r) {
			return
		}
		a.navigate(inbox)
	}
	a.open(r)
}

func (a *client) saveReplyDraft() {
	key := conversationKey(a.run)
	if key == "" || (a.draft == "" && len(a.pendingImages) == 0) {
		return
	}
	if a.replyDrafts == nil {
		a.replyDrafts = make(map[string]replyDraft)
	}
	a.replyDrafts[key] = replyDraft{a.draft, a.pendingImages}
}

func (a *client) restoreReplyDraft(run mobile.RunView) {
	key := conversationKey(run)
	if saved, ok := a.replyDrafts[key]; ok {
		a.draft, a.pendingImages = saved.text, saved.images
		delete(a.replyDrafts, key)
	}
}

func sheetMargin(cx *el.Context) float32 {
	width, _ := cx.ViewportSize()
	return max(0, (width-560)/2)
}
