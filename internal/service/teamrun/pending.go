package teamrun

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// PendingChange is scoped to one session. Checking the original text also
// protects against concurrent edits from another paired device.
type PendingChange struct {
	ID       string `json:"id"`
	Original string `json:"original"`
	Text     string `json:"text,omitempty"`
	Recall   bool   `json:"recall,omitempty"`
}

// PendingID returns an empty ID for claimed turns, initial goals and scheduler
// instructions. Old queues have timestamps but no persistent message IDs.
func (s Session) PendingID(i int) string {
	t := s.Pending[i]
	if t.System || t.Override || s.Status == "cancelling" || i == 0 && (s.Attempt == 0 || s.Status == "running" || s.DshResume != nil) {
		return ""
	}
	if t.ID != "" {
		return t.ID
	}
	if t.At.IsZero() {
		return ""
	}
	return fmt.Sprintf("legacy-%d", t.At.UnixNano())
}

// Use the admission lock even when a separate daemon owns the running turn.
// Never identify an instruction by position, which shifts after each dispatch.
func (q *Queue) ChangePending(ctx context.Context, id string, change PendingChange) error {
	text := strings.TrimSpace(change.Text)
	if change.ID == "" || !change.Recall && (text == "" || len(text) > 100000) {
		return errors.New("无效的待发送消息")
	}
	return q.locked(ctx, func() error {
		s, err := q.Read(id)
		if err != nil {
			return err
		}
		index := -1
		for i := range s.Pending {
			if s.PendingID(i) == change.ID {
				if index >= 0 {
					return errors.New("无法区分待发送消息，请刷新后重试")
				}
				index = i
			}
		}
		if index < 0 {
			return errors.New("消息已发送或已撤回")
		}
		if s.Pending[index].Instruction != change.Original {
			return errors.New("消息已被修改，请重新打开后再操作")
		}
		if !change.Recall {
			s.Pending[index].Instruction = text
			return q.save(s)
		}
		s.Pending = slices.Delete(s.Pending, index, index+1)
		// Removing the message that resumed a paused task must not authorize
		// older follow-ups to bypass the pause.
		if s.Status == "queued" && index == 0 && (len(s.Pending) == 0 || s.BeforeQueue != "" && s.BeforeQueue != "completed") {
			s.Status, s.BeforeQueue = s.BeforeQueue, ""
			if s.Status == "" {
				s.Status = "completed"
			}
			if err := q.save(s); err != nil {
				return err
			}
			if err := os.Remove(q.marker(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		}
		return q.save(s)
	})
}
