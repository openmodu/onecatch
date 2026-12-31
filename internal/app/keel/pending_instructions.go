package keeldesktop

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	desktopservice "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/teamrun"
)

type instructionAction struct{ RunID, InstructionID, Kind string }
type instructionEdit struct {
	RunID, InstructionID, Content string
	Original                      string
	Focus                         bool
}

func (a *app) beginInstructionEdit(id string) {
	item, ok := a.pendingInstruction(id)
	if !ok || a.closed || a.busy || a.loading || a.instructionBusy() {
		return
	}
	a.instructionEdit = instructionEdit{RunID: a.runID, InstructionID: id, Content: item.Content, Original: item.Content, Focus: true}
}

func (a *app) saveInstructionEdit() {
	edit := a.instructionEdit
	if edit.RunID != a.runID || edit.InstructionID == "" || strings.TrimSpace(edit.Content) == "" || a.closed || a.busy || a.loading || a.instructionBusy() {
		return
	}
	action := instructionAction{edit.RunID, edit.InstructionID, "edit"}
	if a.team.pending != nil {
		a.changeTeamInstruction(action, edit.Original, edit.Content)
		return
	}
	a.performInstructionAction(action, func(ctx context.Context) error {
		_, err := a.backend.service.EditInstruction(ctx, edit.RunID, edit.InstructionID, edit.Content)
		return err
	})
}

func (a *app) instructionBusy() bool {
	return a.instructionAction.RunID != "" && a.instructionAction.RunID == a.runID
}

func (a *app) instructions() []domainworkflows.Instruction {
	if a.team.pending != nil {
		return a.team.pending.items
	}
	if a.detail != nil && a.detail.Run.ID == a.runID {
		return a.detail.Instructions
	}
	return nil
}

func (a *app) pendingInstruction(id string) (domainworkflows.Instruction, bool) {
	for _, item := range a.instructions() {
		if item.ID == id && item.Status == domainworkflows.InstructionPending {
			return item, true
		}
	}
	return domainworkflows.Instruction{}, false
}

// Promote the existing instruction in place. Re-enqueueing would duplicate its
// message and attachments and lose its identity in the durable event history.
func applyInstructionAction(ctx context.Context, service *desktopservice.Service, action instructionAction) error {
	if action.Kind == "steer" {
		_, err := service.SteerInstruction(ctx, action.RunID, action.InstructionID)
		return err
	}
	if action.Kind == "remove" {
		return service.RemoveInstruction(ctx, action.RunID, action.InstructionID)
	}
	return fmt.Errorf("unknown instruction action")
}

func (a *app) instructionSteerLabel() string {
	if a.detail == nil {
		return ""
	}
	if a.detail.Run.Status == domainworkflows.RunRunning && a.detail.Active {
		return "调整方向"
	}
	if !a.detail.Active && (a.detail.Run.Status == domainworkflows.RunRunning || desktopservice.CanResumeQueuedInstruction(a.detail.Run)) {
		return "恢复并发送"
	}
	return ""
}

func (a *app) actOnInstruction(id, kind string) {
	item, found := a.pendingInstruction(id)
	if !found || a.closed || a.busy || a.loading || a.instructionBusy() {
		return
	}
	if kind != "remove" && (kind != "steer" || !item.FollowUp || a.instructionSteerLabel() == "") {
		return
	}
	action := instructionAction{a.runID, id, kind}
	if a.team.pending != nil {
		a.changeTeamInstruction(action, item.Content, "")
		return
	}
	a.performInstructionAction(action, func(ctx context.Context) error {
		return applyInstructionAction(ctx, a.backend.service, action)
	})
}

func (a *app) changeTeamInstruction(action instructionAction, original, text string) {
	change := teamrun.PendingChange{ID: action.InstructionID, Original: original, Text: text, Recall: action.Kind == "remove"}
	a.performInstructionAction(action, func(ctx context.Context) error {
		return a.backend.service.ChangeTeamPending(ctx, action.RunID, change)
	})
}

func (a *app) performInstructionAction(action instructionAction, perform func(context.Context) error) {
	a.instructionAction, a.errorText = action, ""
	post := a.postUpdate
	if post == nil {
		post = core.Update
	}
	selection := a.selection
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		err := perform(ctx)
		post(func() {
			if a.closed {
				return
			}
			if a.instructionAction == action {
				a.instructionAction = instructionAction{}
			}
			if a.selection != selection || a.runID != action.RunID {
				return
			}
			a.fail(err)
			if err == nil && a.instructionEdit.RunID == action.RunID && a.instructionEdit.InstructionID == action.InstructionID {
				a.instructionEdit = instructionEdit{}
			}
			// The service may have changed state even on failure (for example a
			// steering rollback). Refresh without touching the current draft.
			if a.team.pending != nil {
				a.team.pending.refresh()
			} else {
				a.reloadRun(action.RunID)
			}
		})
	}()
}

func (a *app) pendingInstructionList(cx *el.Context) el.Element {
	empty := el.Div().Role("list").Name("待执行的后续消息").Hidden(true)
	instructions := a.instructions()
	pendingItems := make([]domainworkflows.Instruction, 0, len(instructions))
	for _, item := range instructions {
		if item.Status == domainworkflows.InstructionPending {
			pendingItems = append(pendingItems, item)
		}
	}
	hasEditor := a.instructionEdit.RunID == a.runID && a.instructionEdit.InstructionID != ""
	if len(pendingItems) == 0 && !hasEditor {
		return empty
	}
	list := pendingMessageList()
	rowIndex := 0
	if hasEditor {
		edit := &a.instructionEdit
		busy := a.instructionBusy() || a.busy || a.loading
		if edit.Focus {
			cx.Focus("pending-instruction-text/" + edit.InstructionID)
			edit.Focus = false
		}
		save := button("保存修改", a.saveInstructionEdit, kit.ButtonPrimary)
		save.SetDisabled(busy || strings.TrimSpace(edit.Content) == "")
		cancel := button("取消编辑", func() { a.instructionEdit = instructionEdit{} }, kit.ButtonGhost)
		cancel.SetDisabled(busy)
		panel := el.Div().ID("pending-instruction-editor").P(10).Gap(6).Bg(theme.Subtle).Child(
			textArea(cx, "pending-instruction-text/"+edit.InstructionID, "编辑后续消息内容", &edit.Content, 2, 4).ReadOnly(busy).WFull().P(6).TextSize(13.5),
			el.Div().Row().Justify(el.End).Gap(6).Child(cancel.Render(cx), save.Render(cx)),
		)
		if _, pending := a.pendingInstruction(edit.InstructionID); !pending {
			panel.Child(el.Text("消息已发送或已删除；编辑内容保留供复制。").TextSize(12).TextColor(theme.Muted))
		}
		list.Child(panel)
		rowIndex++
	}
	for _, item := range pendingItems {
		if rowIndex > 0 {
			list.Child(el.Div().H(el.Dp(1)).WFull().Bg(seamColor))
		}
		instruction := item
		busy := a.instructionBusy() || a.busy || a.loading
		remove := iconAction(cx, "remove-instruction/"+instruction.ID, "删除后续消息", "trash-2", func() { a.actOnInstruction(instruction.ID, "remove") }, false).(*el.DivEl)
		remove.Disabled(busy)
		actions := el.Div().Row().Items(el.Center).Gap(2).NoShrink()
		if label := a.instructionSteerLabel(); instruction.FollowUp && label != "" {
			steer := el.Div().ID("steer-instruction/"+instruction.ID).Role("button").Name(uiText(label)).Focusable(true).CursorPointer().Row().Items(el.Center).Gap(4).H(el.Dp(26)).Px(7).Rounded(6).Disabled(busy).OnClick(func() { a.actOnInstruction(instruction.ID, "steer") }).Hover(func(s *el.Style) { s.Bg(theme.Highlight) }).FocusStyle(neutralFocus).Child(uiassets.Lucide(cx, "corner-down-right", 14, theme.Muted), el.Text(uiText(label)).TextSize(11.5).Medium().TextColor(theme.Muted))
			actions.Child(steer)
		}
		edit := iconAction(cx, "edit-instruction/"+instruction.ID, "编辑后续消息", "square-pen", func() { a.beginInstructionEdit(instruction.ID) }, false).(*el.DivEl)
		edit.Disabled(busy || a.instructionEdit.RunID == a.runID && a.instructionEdit.InstructionID != "")
		if a.team.pending != nil {
			actions.Child(a.team.copyActions.render(cx, "copy-pending/"+instruction.ID, "复制待发送消息", func() string { return instruction.Content }, false))
		}
		actions.Child(edit, remove)

		row := a.pendingMessageRow(cx, instruction.ID, instruction.Content, instruction.Attachments, actions)
		list.Child(row)
		rowIndex++
	}
	return pendingMessageTray(cx, list, len(pendingItems))
}

func pendingMessageList() *el.DivEl {
	return el.Div().Role("list").Name("待执行的后续消息").MaxH(el.Dp(176)).ScrollY().Bg(mixColor(theme.Surface, theme.Subtle, .55))
}

func (a *app) pendingMessageRow(cx *el.Context, id, text string, paths []string, actions el.Element) el.Element {
	attachments := instructionAttachments(paths)
	content := strings.TrimSpace(text)
	contentMuted := false
	if content == "" {
		imgCount := 0
		for _, att := range attachments {
			if att.isImage() {
				imgCount++
			}
		}
		if imgCount > 0 && imgCount == len(attachments) {
			if imgCount == 1 {
				content = "图片附件"
			} else {
				content = fmt.Sprintf("%d 张图片", imgCount)
			}
		} else {
			content = fmt.Sprintf("%d 个附件", len(attachments))
		}
		contentMuted = true
	}
	textEl := el.Text(content).TextSize(13).LineHeight(1.35).MaxLines(1).Grow().W(el.Dp(0))
	if contentMuted {
		textEl.TextColor(theme.Muted)
	}
	row := el.Div().Role("listitem").Name(content).ID("pending-instruction/" + id).
		Row().Items(el.Center).Gap(8).MinH(el.Dp(42)).Pl(12).Pr(8).Py(6)
	if len(attachments) > 0 {
		row.Child(a.pendingInlineAttachments(cx, attachments, "pending/"+id))
	} else {
		row.Child(uiassets.Lucide(cx, "corner-down-right", 13, theme.Muted))
	}
	row.Child(textEl)
	if actions != nil {
		row.Child(actions)
	}
	return row
}

func pendingMessageTray(cx *el.Context, list el.Element, count int) el.Element {
	trayInner := el.Div().WFull().RoundedCorners(11, 11, 0, 0).Bg(theme.Subtle)
	if count > 0 {
		header := el.Div().Row().Items(el.Center).Gap(6).H(el.Dp(28)).Px(12).Child(
			uiassets.Lucide(cx, "list-end", 13, theme.Muted),
			el.Text(fmt.Sprintf("待发送队列 · %d", count)).TextSize(11.5).Medium().TextColor(theme.Muted),
		)
		trayInner.Child(header, el.Div().H(el.Dp(1)).WFull().Bg(seamColor))
	}
	trayInner.Child(list)
	return el.Div().Mx(16).P(1).Pb(0).RoundedCorners(12, 12, 0, 0).Bg(cardBorderColor).Child(trayInner)
}
