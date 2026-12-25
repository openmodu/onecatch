package keeldesktop

import (
	"context"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/service/skillmanager"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type libraryState struct {
	Queue             bool
	Skills            []skillmanager.Skill
	SkillSearch       string
	SkillName         string
	SkillDoc          *skillmanager.SkillDocument
	SkillLoading      bool
	SkillVersion      uint64
	Usage             []agentrun.AccountUsage
	UsageLoading      bool
	UsageFilter       string
	UsageChart        *kit.ChartView
	UsageHeatmapReady string
	UsageChartKey     string
	UsageVersion      uint64
	UsageErrors       map[string]string
}

func (a *app) initLibrary() {
	a.library.UsageErrors = map[string]string{}
}

func (a *app) loadUsage(refresh bool) {
	if a.library.UsageLoading {
		return
	}
	ids := []string{}
	for _, r := range a.runtimes {
		if r.Enabled && r.Available {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	a.library.UsageLoading = true
	a.library.UsageVersion++
	version := a.library.UsageVersion
	go func() {
		items := []agentrun.AccountUsage{}
		failures := map[string]string{}
		for _, id := range ids {
			ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
			var item agentrun.AccountUsage
			var err error
			if refresh {
				item, err = a.backend.service.SyncAccountUsage(ctx, id)
			} else {
				item, err = a.backend.service.GetAccountUsage(ctx, id)
			}
			cancel()
			if err != nil {
				failures[id] = err.Error()
			} else {
				items = append(items, item)
			}
		}
		core.Update(func() {
			if a.closed || version != a.library.UsageVersion {
				return
			}
			a.library.UsageLoading = false
			a.library.Usage, a.library.UsageErrors = items, failures
		})
	}()
}
