package desktop

import (
	"context"

	workflows "github.com/openmodu/onecatch/internal/domain/workflows"
)

// StartRunLoop applies the composer's choice to the private run
// definition before dispatch. The shared workflow's default stays unchanged.
func (a *Service) StartRunLoop(ctx context.Context, taskID string, enabled bool) (workflows.Run, error) {
	return a.startRun(ctx, taskID, &enabled)
}
