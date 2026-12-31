package mobile

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/app/inputnav"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type questionDraft struct {
	runID   string
	request *agentrun.UserInputRequest
	fields  []answerField
	sent    bool
}

type answerField struct {
	selected      string
	multiSelected map[string]bool
	text          string
}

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
		q := d.request.Questions[i]
		var value string
		if q.MultiSelect {
			var parts []string
			for _, opt := range q.Options {
				if f.multiSelected[opt.Label] {
					parts = append(parts, opt.Label)
				}
			}
			if custom := strings.TrimSpace(f.text); custom != "" {
				parts = append(parts, custom)
			}
			value = strings.Join(parts, "\n")
		} else {
			value = strings.TrimSpace(f.text)
			if value == "" {
				value = strings.TrimSpace(f.selected)
			}
		}
		if value == "" {
			return nil
		}
		out[q.ID] = value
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
		question := q
		f := &d.fields[i]
		title := question.Question
		if len(d.fields) > 1 {
			title = fmt.Sprintf("%d. %s", i+1, title)
		}
		if question.MultiSelect {
			title += "（可多选）"
		}
		card.Child(el.Text(title).Medium().TextSize(subSize).TextColor(ui.ink).LineHeight(1.4))
		for _, opt := range question.Options {
			option := opt
			if strings.TrimSpace(option.Label) == "" {
				continue
			}
			selected := strings.TrimSpace(f.text) == "" && f.selected == option.Label
			if question.MultiSelect {
				selected = f.multiSelected[option.Label]
			}
			border, ink, fill := ui.seam, ui.ink, ui.surface
			if selected {
				border, ink, fill = ui.accent, ui.accentInk, ui.accentSoft
			}
			text := el.Div().Grow().W(el.Dp(0)).Gap(3).Child(el.Text(option.Label).TextSize(captionSize).TextColor(ink).LineHeight(1.4))
			if option.Description != "" {
				text.Child(el.Text(option.Description).TextSize(microSize).TextColor(ui.muted).LineHeight(1.4))
			}
			var indicator el.Element
			if question.MultiSelect {
				box := el.Div().NoShrink().W(el.Dp(15)).H(el.Dp(15)).Rounded(4).Border(1, ui.faint).Center()
				if selected {
					box = el.Div().NoShrink().W(el.Dp(15)).H(el.Dp(15)).Rounded(4).Bg(ui.accent).Center().Child(
						assets.Lucide(cx, "check", 10, ui.onAccent),
					)
				}
				indicator = box
			} else {
				radio := el.Div().NoShrink().W(el.Dp(14)).H(el.Dp(14)).Rounded(7).Border(1, ui.faint).Center()
				if selected {
					radio.Border(1, ui.accent).Child(el.Div().W(el.Dp(8)).H(el.Dp(8)).Rounded(4).Bg(ui.accent))
				}
				indicator = radio
			}
			card.Child(row().Bg(fill).Name(option.Label).Gap(8).Rounded(10).MinH(el.Dp(44)).Px(10).Py(7).Border(1, border).
				Active(func(s *el.Style) { s.Bg(ui.subtle) }).
				OnClick(func() {
					if a.busy || d.sent {
						return
					}
					if question.MultiSelect {
						if f.multiSelected == nil {
							f.multiSelected = make(map[string]bool)
						}
						if f.multiSelected[option.Label] {
							delete(f.multiSelected, option.Label)
						} else {
							f.multiSelected[option.Label] = true
						}
					} else {
						f.selected, f.text = option.Label, ""
					}
				}).
				Child(indicator, text))
		}
		hint := "输入回答"
		if len(question.Options) > 0 {
			if question.MultiSelect {
				hint = "可补充其他回答"
			} else {
				hint = "或输入其他回答"
			}
		}
		id := fmt.Sprintf("question/%s/%s/%d", d.runID, d.request.ID, i)
		card.Child(a.attachPasteReader(inputnav.TextArea(cx, id).Name(title).Bind(&f.text).ReadOnly(a.busy || d.sent).Placeholder(hint).
			AutoGrow(1, 3).TextSize(subSize).TextColor(ui.ink).
			MinH(el.Dp(44)).Px(12).Py(10).Rounded(10).Bg(ui.canvas).Border(1, ui.border).
			FocusStyle(func(s *el.Style) { s.BorderColor(ui.accent).Bg(ui.surface) }).
			WFull().NoShrink(), a.busy || d.sent))
	}
	label := "提交回答"
	if d.sent {
		label = "已提交"
	}
	card.Child(primaryButtonText(label, func() { a.submitQuestions(d) }, d.sent || a.busy || d.answers() == nil, el.Text(label).Medium().TextSize(subSize)).MinH(el.Dp(44)).Rounded(10))
	return card
}
