package mobile

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type questionDraft struct {
	runID   string
	request *agentrun.UserInputRequest
	fields  []answerField
	sent    bool
}

type answerField struct{ selected, text string }

func newQuestionDraft(runID string, req *agentrun.UserInputRequest) *questionDraft {
	if req == nil || req.ID == "" || len(req.Questions) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, q := range req.Questions {
		if q.IsSecret || q.ID == "" || seen[q.ID] || strings.TrimSpace(q.Question) == "" {
			return nil
		}
		seen[q.ID] = true
	}
	return &questionDraft{runID: runID, request: req, fields: make([]answerField, len(req.Questions))}
}

func (d *questionDraft) answers() map[string]string {
	out := make(map[string]string, len(d.fields))
	for i, f := range d.fields {
		value := strings.TrimSpace(f.text)
		if value == "" {
			value = strings.TrimSpace(f.selected)
		}
		if value == "" {
			return nil
		}
		out[d.request.Questions[i].ID] = value
	}
	return out
}

func (a *client) submitQuestions(d *questionDraft) {
	if a.busy || d.sent || d.runID != a.run.ID {
		return
	}
	answers := d.answers()
	if answers == nil {
		a.showToast("请回答所有问题后再提交")
		return
	}
	a.request(func(ctx context.Context) (commit, error) {
		err := a.service.RespondUserInput(ctx, d.runID, d.request.ID, agentrun.UserInputResponse{Answers: answers})
		if err != nil {
			var remote worker.RemoteError
			msg := "未确认答案送达，请刷新查看问题是否仍待回答"
			if errors.As(err, &remote) && remote.Code == "worker_unsupported" {
				msg = "请更新电脑端后重试，或在电脑上回答"
			}
			return func() { a.read(false); a.showToast(msg) }, nil
		}
		return func() { d.sent = true; a.showToast("回答已提交"); a.read(false) }, nil
	})
}

func (a *client) questionCard(cx *el.Context, d *questionDraft) el.Element {
	card := el.Div().WFull().Rounded(14).Bg(ui.surface).Border(1, ui.seam).P(12).Gap(8)
	card.Child(el.Text("等待回答").Medium().TextSize(microSize).TextColor(ui.accentInk))
	for i, q := range d.request.Questions {
		f := &d.fields[i]
		title := q.Question
		if len(d.fields) > 1 {
			title = fmt.Sprintf("%d. %s", i+1, title)
		}
		card.Child(el.Text(title).Medium().TextSize(subSize).TextColor(ui.ink).LineHeight(1.4))
		for _, opt := range q.Options {
			if strings.TrimSpace(opt.Label) == "" {
				continue
			}
			selected := strings.TrimSpace(f.text) == "" && f.selected == opt.Label
			border, ink, fill := ui.seam, ui.ink, ui.surface
			if selected {
				border, ink, fill = ui.accent, ui.accentInk, ui.accentSoft
			}
			text := el.Div().Grow().W(el.Dp(0)).Gap(3).Child(el.Text(opt.Label).TextSize(captionSize).TextColor(ink).LineHeight(1.4))
			if opt.Description != "" {
				text.Child(el.Text(opt.Description).TextSize(microSize).TextColor(ui.muted).LineHeight(1.4))
			}
			radio := el.Div().NoShrink().W(el.Dp(14)).H(el.Dp(14)).Rounded(7).Border(1, ui.faint).Center()
			if selected {
				radio.Border(1, ui.accent).Child(el.Div().W(el.Dp(8)).H(el.Dp(8)).Rounded(4).Bg(ui.accent))
			}
			card.Child(row().Bg(fill).Name(opt.Label).Gap(8).Rounded(10).MinH(el.Dp(44)).Px(10).Py(7).Border(1, border).
				Active(func(s *el.Style) { s.Bg(ui.subtle) }).
				OnClick(func() {
					if !a.busy && !d.sent {
						f.selected, f.text = opt.Label, ""
					}
				}).
				Child(radio, text))
		}
		hint := "输入回答"
		if len(q.Options) > 0 {
			hint = "或输入其他回答"
		}
		id := fmt.Sprintf("question/%s/%s/%d", d.runID, d.request.ID, i)
		card.Child(a.styledInputSize(cx, id, title, hint, &f.text, a.busy || d.sent, subSize).H(el.Dp(44)).Rounded(10))
	}
	label := "提交回答"
	if d.sent {
		label = "已提交"
	}
	card.Child(primaryButtonText(label, func() { a.submitQuestions(d) }, d.sent || a.busy || d.answers() == nil, el.Text(label).Medium().TextSize(subSize)).MinH(el.Dp(44)).Rounded(10))
	return card
}
