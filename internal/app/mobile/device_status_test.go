package mobile

import (
	"context"
	"testing"

	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func TestPairedDeviceStatus(t *testing.T) {
	pc := worker.Info{ID: "pc", BaseURL: "https://old:9232"}
	a := &client{device: pc, devices: []worker.Info{pc, {ID: "other"}}, deviceStatuses: map[string]deviceStatus{}}
	status := mobile.WorkerStatus{Worker: worker.Info{ID: "pc", BaseURL: "https://new:9232"}, Health: worker.Health{WorkerID: "pc"}, LatencyMilliseconds: 12}
	if !a.applyDeviceCheck("pc", status, nil) || a.applyDeviceCheck("pc", status, nil) {
		t.Fatal("only changed checks should trigger redraw")
	}
	if a.deviceStatuses["pc"] != (deviceStatus{"在线", 12}) || a.devices[0].BaseURL != status.Worker.BaseURL || a.device.BaseURL != status.Worker.BaseURL {
		t.Fatal("missing verified address or latency")
	}
	a.applyDeviceCheck("other", status, nil)
	if a.deviceStatuses["other"].label != "身份不符" || a.devices[1].BaseURL != "" {
		t.Fatal("accepted another computer's address")
	}
	a.applyDeviceCheck("other", mobile.WorkerStatus{}, worker.RemoteError{Code: "worker_unauthorized"})
	if a.deviceStatuses["other"].label != "需授权" {
		t.Fatal("missing authorization status")
	}
	a.applyDeviceCheck("pc", mobile.WorkerStatus{}, context.DeadlineExceeded)
	if a.deviceStatuses["pc"] != (deviceStatus{label: "不可达"}) || a.device.ID != "pc" {
		t.Fatal("offline selection should stay selected without a latency")
	}
}

func TestDeviceCheckCancellation(t *testing.T) {
	for _, leave := range []func(*client){func(a *client) { a.navigate(inbox) }, func(a *client) { a.setForeground(false) }} {
		ctx, cancel := context.WithCancel(context.Background())
		a := &client{page: pairing, cancelChecks: cancel}
		leave(a)
		if ctx.Err() == nil || a.cancelChecks != nil {
			t.Fatal("device checks still running")
		}
		cancel()
	}
}
