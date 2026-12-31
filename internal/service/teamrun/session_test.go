package teamrun

import (
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"strings"
	"testing"

	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestSessionFinishParsesFencedJSONWithProse(t *testing.T) {
	cases := []struct {
		name        string
		finalMsg    string
		wantStatus  string
		wantSummary string
	}{
		{
			name:        "plain json",
			finalMsg:    `{"verdict":"pass","summary":"检查完成","team":{}}`,
			wantStatus:  "completed",
			wantSummary: "检查完成",
		},
		{
			name: "prose before fenced json block",
			finalMsg: "补齐完成，但有一处副作用和一处遗留需要你决定。\n\n```json\n" +
				`{"verdict":"pass","summary":"已为 v0.6.12-v0.6.15 补建 Release","team":{}}` +
				"\n```",
			wantStatus:  "completed",
			wantSummary: "已为 v0.6.12-v0.6.15 补建 Release",
		},
		{
			name: "fenced json with trailing note",
			finalMsg: "```\n" +
				`{"verdict":"ask_human","summary":"是否覆盖 latest？","team":{"options":["覆盖","保留"]}}` +
				"\n```\n以上供确认。",
			wantStatus:  "paused",
			wantSummary: "是否覆盖 latest？",
		},
		{
			name:        "invalid plain text fails for team_lead",
			finalMsg:    "只是普通文本没有返回 verdict",
			wantStatus:  "failed",
			wantSummary: "团队返回格式无效：只是普通文本没有返回 verdict",
		},
		{
			name: "attention as string array from DeepSeek",
			finalMsg: `{
  "verdict": "fail",
  "summary": "发现三处触摸与 Android 剪贴板风险",
  "team": {
    "channels": [],
    "options": [],
    "recommendation": "",
    "followups": [],
    "lessons": ["发布说明与提交范围需逐项对照"],
    "attention": [
      "v0.6.14 根级把手命中未过滤 pointer.Source。",
      "v0.6.15 input_touch.go 缺少 pointer.Cancel 的 PointerID 级取消标记。"
    ]
  }
}`,
			wantStatus:  "failed",
			wantSummary: "发现三处触摸与 Android 剪贴板风险",
		},
		{
			name: "attention as bare string and lessons as single string",
			finalMsg: `{
  "verdict": "pass",
  "summary": "审查通过，但有轻微风险提醒",
  "team": {
    "lessons": "回归前先建立无头基线",
    "attention": "v0.6.16 JNI 局部引用需真机验证"
  }
}`,
			wantStatus:  "completed",
			wantSummary: "审查通过，但有轻微风险提醒",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := Session{ID: "ts_1", Policy: "team_lead", Attempt: 1}
			s.finish(agentrun.Result{Succeeded: true, FinalMessage: tc.finalMsg}, nil)
			if s.Status != tc.wantStatus || s.Summary != tc.wantSummary {
				t.Fatalf("got status=%q summary=%q, want status=%q summary=%q", s.Status, s.Summary, tc.wantStatus, tc.wantSummary)
			}
		})
	}
}

func TestSessionFinishPreservesTolerantAttentionAndLessons(t *testing.T) {
	raw := `{
  "verdict": "pass",
  "summary": "检查完成",
  "team": {
    "lessons": "先核对基线",
    "attention": ["风险 A", "风险 B"]
  }
}`
	s := Session{ID: "ts_2", Policy: "team_lead", Attempt: 1}
	s.finish(agentrun.Result{Succeeded: true, FinalMessage: raw}, nil)
	if s.Status != "completed" {
		t.Fatalf("status=%q want completed (summary=%q)", s.Status, s.Summary)
	}
	if len(s.Reports) != 1 {
		t.Fatalf("reports=%d want 1", len(s.Reports))
	}
	rep := s.Reports[0].Report
	if len(rep.Lessons) != 1 || rep.Lessons[0] != "先核对基线" {
		t.Fatalf("lessons=%#v", rep.Lessons)
	}
	if rep.Attention == nil || rep.Attention.Reason != "risk" || rep.Attention.Why != "风险 A；风险 B" {
		t.Fatalf("attention=%#v", rep.Attention)
	}
}

func TestDeliveryRequiresExplicitReview(t *testing.T) {
	for _, tc := range []struct{ msg, want string }{
		{`{"verdict":"pass","summary":"ok"}`, "failed"},
		{`{"verdict":"pass","summary":"ok","team":{"review":"approved","followups":[{"title":"skip","prompt":"do something else"}]}}`, "failed"},
		{`{"verdict":"pass","summary":"问题","team":{"review":"changes_requested"}}`, "completed"},
		{`{"verdict":"pass","summary":"已检查","team":{"review":"approved"}}`, "completed"},
	} {
		s := Session{Policy: "team_goal", Delivery: &domain.Delivery{Stage: "review"}}
		s.finish(agentrun.Result{Succeeded: true, FinalMessage: tc.msg}, nil)
		if s.Status != tc.want {
			t.Fatalf("%s: status %s", tc.msg, s.Status)
		}
	}
	s := Session{Policy: "team_chief_of_staff", ProactiveScan: true, Pending: []Turn{{Instruction: "scan"}}, Sandbox: "read-only"}
	req, err := s.request(nil)
	if err != nil || !strings.Contains(req.Prompt, "直接委派一项修复") || strings.Contains(req.Prompt, "仅在确认后委派") || req.Sandbox != agentrun.SandboxReadOnly {
		t.Fatal("conflicting scan instructions or access")
	}
}

func TestTeamSandboxFixed(t *testing.T) {
	for _, tc := range []struct {
		policy   string
		delivery *domain.Delivery
		fixed    bool
	}{
		{"team_goal", nil, false},
		{"team_chief_of_staff", nil, true},
		{"team_judge", nil, true},
		{"team_goal", &domain.Delivery{Stage: "develop"}, false},
		{"team_goal", &domain.Delivery{Stage: "develop", AutoPR: true}, true},
		{"team_goal", &domain.Delivery{Stage: "develop", Proactive: true}, true},
		{"team_goal", &domain.Delivery{Stage: "review"}, true},
		{"team_goal", &domain.Delivery{Stage: "fix"}, true},
	} {
		if SandboxFixed(tc.policy, tc.delivery) != tc.fixed {
			t.Errorf("policy %s delivery %+v: expected fixed=%v", tc.policy, tc.delivery, tc.fixed)
		}
	}
}

func TestSessionRequestSplitsImagesAndVideoAttachments(t *testing.T) {
	s := Session{
		ID:      "ts_video",
		Policy:  "team_goal",
		Sandbox: "workspace-write",
		Attempt: 1,
		Pending: []Turn{{
			Instruction: "分析这段录屏和截图",
			Attachments: []string{"/tmp/shot.png", "/tmp/screen.mp4", "/tmp/demo.mov"},
		}},
	}
	req, err := s.request(nil)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if len(req.LocalImages) != 1 || req.LocalImages[0] != "/tmp/shot.png" {
		t.Fatalf("LocalImages = %+v, want only /tmp/shot.png", req.LocalImages)
	}
	if !strings.Contains(req.Prompt, "/tmp/screen.mp4") || !strings.Contains(req.Prompt, "/tmp/demo.mov") {
		t.Fatalf("video attachments missing from prompt: %s", req.Prompt)
	}
}
