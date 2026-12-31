package teamrun

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

// DshResume is attached to the already logged head turn. The normal scheduler
// and session lease own retries, including after a desktop/daemon handover.
type DshResume struct {
	Count int
	Next  time.Time
}

var dshResumeDelays = [...]time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}

func (s *Session) deferDshResume(now time.Time) {
	if s.DshResume == nil {
		s.DshResume = &DshResume{}
	}
	r := s.DshResume
	if r.Count >= len(dshResumeDelays) {
		r.Next = time.Time{}
		s.Status, s.Summary = "paused", "DSH 会话仍被占用，消息未发送。请释放原会话后手动重试。"
		return
	}
	r.Next = now.Add(dshResumeDelays[r.Count])
	r.Count++
	s.Status, s.Summary = "queued", "DSH 会话被占用，消息未发送。稍后自动重试。"
}

func (s *Session) CanRetryDsh() bool {
	if s.Harness != string(agentrun.RuntimeDsh) || s.AgentSession == "" || s.Attempt < 1 {
		return false
	}
	if s.DshResume != nil {
		return s.Status == "paused" && len(s.Pending) > 0
	}
	// Old builds consumed the pending turn on an explicit ACP resume
	// rejection. Never match a substring in a model's failure report.
	return s.Status == "failed" && s.Summary == agentrun.ErrDshSessionBusy.Error()+": "+s.AgentSession
}

// RetryDsh is an explicit user action. Recheck the observed turn under the
// admission lock so a second click cannot submit another copy.
func (q *Queue) RetryDsh(ctx context.Context, id string, attempt int) error {
	err := q.locked(ctx, func() error {
		s, err := q.Read(id)
		if err != nil {
			return err
		}
		if s.Attempt != attempt || !s.CanRetryDsh() {
			return errors.New("DSH 会话状态已变化，请刷新后再试")
		}
		if s.DshResume == nil {
			turn, err := q.legacyDshTurn(s)
			if err != nil {
				return err
			}
			s.Pending = append([]Turn{turn}, s.Pending...)
			// The new result will have the same turn ID. Drop only the old
			// busy placeholder from the bounded preview, never the event log.
			if n := len(s.History); n > 0 {
				last := s.History[n-1]
				if last.ID == fmt.Sprintf("result/%s/%d", id, attempt) && last.Kind == "result" && last.Text == s.Summary {
					s.History = s.History[:n-1]
				}
			}
		}
		s.DshResume = &DshResume{}
		s.Status, s.Summary = "queued", "等待恢复 DSH 会话"
		if err := localfile.WriteTextAtomic(q.marker(id), ""); err != nil {
			return err
		}
		return q.save(s)
	})
	if err == nil {
		_ = q.Pump(ctx)
	}
	return err
}

func (q *Queue) legacyDshTurn(s Session) (Turn, error) {
	records, end, err := q.Records(s.ID, 0)
	if err != nil {
		return Turn{}, err
	}
	base, _, err := q.sessionBase(s.ID)
	if err != nil {
		return Turn{}, err
	}
	info, err := os.Stat(base + ".jsonl")
	if err != nil {
		return Turn{}, err
	}
	// Reject incomplete records, duplicate inputs and any evidence of
	// delivery. The log carries no permission override, so never infer one.
	unsafe := errors.New("无法确认上次消息未发送，请核对原会话")
	if end != info.Size() || len(records) == 0 {
		return Turn{}, unsafe
	}
	last := records[len(records)-1]
	if last.Turn != s.Attempt || !last.Owner || last.Event.Kind != agentrun.KindMessage || strings.TrimSpace(last.Event.Text) == "" {
		return Turn{}, unsafe
	}
	for _, r := range records[:len(records)-1] {
		if r.Turn >= s.Attempt {
			return Turn{}, unsafe
		}
	}
	return Turn{Instruction: last.Event.Text, Attachments: last.Event.Attachments, At: last.Event.At}, nil
}
