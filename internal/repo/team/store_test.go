package team

import (
	"context"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"testing"
	"time"
)

func TestStoreReopenAndCrossInstanceExclusion(t *testing.T) {
	root := t.TempDir()
	a, b := New(root), New(root)
	ctx := context.Background()
	release, err := a.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Lock(ctx); err == nil {
		t.Fatal("second instance acquired lock")
	}
	s := domain.State{Version: 1, Paused: true, Jobs: []domain.Job{{ID: "goal", NextRun: time.Now().UTC(), Status: "waiting", TaskID: "task"}}}
	if err := a.Save(s); err != nil {
		t.Fatal(err)
	}
	release()
	release, err = b.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	got, err := b.Load()
	if err != nil || !got.Paused || got.Jobs[0].TaskID != "task" || !got.Jobs[0].NextRun.Equal(s.Jobs[0].NextRun) {
		t.Fatalf("reopen %+v %v", got, err)
	}
}
