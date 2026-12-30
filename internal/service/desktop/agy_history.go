package desktop

import (
	"context"
	"strings"
	"time"

	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// Older clients persisted the ACP acknowledgement as a synthetic error and
// failed result. Require the matching host interruption before removing either.
func legacyAgyCancellation(step domainworkflows.StepRun, views []RuntimeEventView) bool {
	n := len(views)
	return step.Runtime == string(agentrun.RuntimeAgy) && step.Status == domainworkflows.StepRunInterrupted &&
		step.Error == context.Canceled.Error() && n >= 2 &&
		views[n-2].Kind == string(agentrun.KindError) && views[n-2].Text == "Antigravity CLI stopped: cancelled" &&
		views[n-1].Kind == string(agentrun.KindResult) && views[n-1].Failed
}

func restoreAgyCancellation(step domainworkflows.StepRun, views []RuntimeEventView, events []domainworkflows.WorkflowEvent) []RuntimeEventView {
	views = views[:len(views)-2]
	// Without a recorded steer we cannot distinguish a silent tool failure
	// from a tool interrupted by the host. Preserve all earlier failures.
	for _, event := range events {
		if event.Type != "instruction.steered" || event.At.Before(step.StartedAt) || event.At.After(step.FinishedAt) {
			continue
		}
		for i := range views {
			v := &views[i]
			if v.Kind != string(agentrun.KindToolResult) || !v.Failed || v.Text != "" || v.CommandFailure != nil || !strings.HasPrefix(v.StreamID, "agy-tool-") {
				continue
			}
			if at, err := time.Parse(time.RFC3339Nano, v.At); err == nil && !at.Before(event.At) {
				v.Failed, v.Text = false, "已中断"
			}
		}
		break
	}
	return views
}
