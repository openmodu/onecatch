package mobile

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
)

type deviceStatus struct {
	label   string
	latency int64
}

func checkedDevice(id string, status mobile.WorkerStatus, err error) deviceStatus {
	var remote worker.RemoteError
	switch {
	case errors.As(err, &remote) && remote.Code == "worker_unauthorized":
		return deviceStatus{label: "需授权"}
	case err != nil:
		return deviceStatus{label: "不可达"}
	case status.Health.WorkerID != id:
		return deviceStatus{label: "身份不符"}
	default:
		return deviceStatus{label: "在线", latency: status.LatencyMilliseconds}
	}
}

func (a *client) stopDeviceChecks() {
	if a.cancelChecks != nil {
		a.cancelChecks()
		a.cancelChecks = nil
	}
}

// Keep the list independent of foreground actions like pairing and discovery.
// Cancellation also discards results already queued for the next UI frame.
func (a *client) checkDevices() {
	a.stopDeviceChecks()
	if (a.page != pairing && !a.hostMenuOpen) || a.unfocused || a.service == nil || len(a.devices) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelChecks = cancel
	a.deviceStatuses = make(map[string]deviceStatus, len(a.devices))
	ids := make([]string, len(a.devices))
	for i, d := range a.devices {
		ids[i] = d.ID
	}
	service := a.service
	go func() {
		for {
			var checks sync.WaitGroup
			slots := make(chan struct{}, 4)
			for _, id := range ids {
				select {
				case <-ctx.Done():
					return
				case slots <- struct{}{}:
				}
				checks.Go(func() {
					defer func() { <-slots }()
					a.checkDevice(ctx, service, id)
				})
			}
			checks.Wait()
			select {
			case <-ctx.Done():
				return
			case <-time.After(20 * time.Second):
			}
		}
	}()
}

func (a *client) checkDevice(ctx context.Context, service *mobile.Service, id string) {
	probe, stop := context.WithTimeout(ctx, 9*time.Second)
	defer stop()
	status, err := service.CheckWorker(probe, id)
	if ctx.Err() != nil {
		return
	}
	core.UpdateIf(func() bool {
		if ctx.Err() != nil {
			return false
		}
		return a.applyDeviceCheck(id, status, err)
	})
}

func (a *client) applyDeviceCheck(id string, status mobile.WorkerStatus, err error) bool {
	result := checkedDevice(id, status, err)
	changed := a.deviceStatuses[id] != result
	a.deviceStatuses[id] = result
	// A verified discovery result may have relocated this computer.
	if err == nil && status.Health.WorkerID == id && status.Worker.BaseURL != "" {
		for i, d := range a.devices {
			if d.ID == id && d.BaseURL != status.Worker.BaseURL {
				a.devices[i].BaseURL = status.Worker.BaseURL
				if a.device.ID == id {
					a.device.BaseURL = status.Worker.BaseURL
				}
				return true
			}
		}
	}
	return changed
}

func (s deviceStatus) badge() el.Element {
	label, fg := s.label, ui.muted
	switch label {
	case "":
		label = "检测中"
	case "在线":
		fg = ui.success
		label = fmt.Sprintf("在线 · %d ms", s.latency)
	case "需授权", "身份不符":
		fg = ui.warning
	case "不可达":
		fg = ui.danger
	}
	return row().NoShrink().Gap(5).Name(label).Child(
		el.Div().Size(el.Dp(6)).Rounded(3).Bg(fg),
		el.Text(label).Medium().TextSize(captionSize).TextColor(fg),
	)
}
