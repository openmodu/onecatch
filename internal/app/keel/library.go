package keeldesktop

import (
	"context"
	"reflect"
	"slices"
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
	usageIDs          []string
	usageRetryAfter   time.Time
	usageRequest      uint64
	UsageFilter       string
	UsageChart        *kit.ChartView
	UsageHeatmapReady string
	UsageHeatmapGrab  float32
	UsageChartKey     string
	UsageVersion      uint64
	UsageErrors       map[string]string
}

func (a *app) initLibrary() {
	a.library.UsageErrors = map[string]string{}
}

func (l *libraryState) setUsage(items []agentrun.AccountUsage) {
	if !reflect.DeepEqual(l.Usage, items) {
		l.Usage = items
		l.UsageVersion++
	}
	if !slices.ContainsFunc(items, func(item agentrun.AccountUsage) bool {
		return string(item.Runtime) == l.UsageFilter
	}) {
		l.UsageFilter = ""
	}
}

func (a *app) loadUsage(refresh bool) {
	var ids []string
	for _, r := range a.runtimes {
		if r.Enabled && r.Available {
			ids = append(ids, r.ID)
		}
	}
	l := &a.library
	if !slices.Equal(ids, l.usageIDs) {
		l.usageIDs = ids
		l.usageRequest++
		l.UsageLoading = false
		l.UsageErrors = nil
		l.usageRetryAfter = time.Time{}
	}
	if l.UsageLoading {
		return
	}
	service := a.backend.service
	items, pending := service.CachedAccountUsage(ids)
	l.setUsage(items)
	if refresh {
		pending = ids
	} else if time.Now().Before(l.usageRetryAfter) {
		return
	}
	if len(pending) == 0 {
		l.UsageErrors = nil
		return
	}
	l.UsageLoading = true
	request := l.usageRequest
	go func() {
		failures := map[string]string{}
		for _, id := range pending {
			ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
			var err error
			if refresh {
				_, err = service.SyncAccountUsage(ctx, id)
			} else {
				_, err = service.GetAccountUsage(ctx, id)
			}
			cancel()
			if err != nil {
				failures[id] = err.Error()
			}
		}
		core.UpdateIf(func() bool {
			if a.closed || request != l.usageRequest {
				return false
			}
			l.UsageLoading = false
			l.UsageErrors = failures
			items, stale := service.CachedAccountUsage(ids)
			l.setUsage(items)
			// Avoid repeatedly probing unavailable providers on quick page switches.
			l.usageRetryAfter = time.Time{}
			if len(stale) > 0 {
				l.usageRetryAfter = time.Now().Add(time.Minute)
			}
			return a.page == "usage"
		})
	}()
}
