package team

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type memoryRepo struct {
	mu   sync.Mutex
	s    domain.State
	fail bool
}

func (r *memoryRepo) Lock(context.Context) (func(), error) { r.mu.Lock(); return r.mu.Unlock, nil }
func (r *memoryRepo) Load() (domain.State, error) {
	s := r.s
	s.Jobs = append([]domain.Job(nil), s.Jobs...)
	return s, nil
}
func (r *memoryRepo) Save(s domain.State) error {
	if r.fail {
		return errors.New("disk full")
	}
	r.s = s
	r.s.Jobs = append([]domain.Job(nil), s.Jobs...)
	return nil
}

type fakeExecutor struct {
	prepared, dispatched, polled int
	status                       string
	dispatchErr, errorInspect    error
	ready                        bool
}

func (e *fakeExecutor) Cancel(context.Context, string, *int) error {
	e.status = "cancelled"
	return nil
}

func (e *fakeExecutor) Resume(context.Context, string, string) error {
	e.status = "running"
	return nil
}
func (e *fakeExecutor) Validate(context.Context, domain.Job) error { return nil }
func (e *fakeExecutor) Prepare(context.Context, domain.Job) (string, error) {
	e.prepared++
	e.status = "ready"
	return fmt.Sprint(e.prepared), nil
}
func (e *fakeExecutor) Dispatch(context.Context, string) error {
	e.dispatched++
	if e.dispatchErr == nil {
		e.status = "running"
	}
	return e.dispatchErr
}
func (e *fakeExecutor) Inspect(context.Context, string) (Observation, error) {
	return Observation{Status: e.status, RunID: "run", Summary: "result"}, e.errorInspect
}
func (e *fakeExecutor) PollWait(context.Context, string) (bool, error) {
	e.polled++
	if e.ready {
		e.status = "running"
	}
	return e.ready, nil
}
func fixture(t *testing.T, interval int) (*Usecase, *memoryRepo, *fakeExecutor, *time.Time, string) {
	t.Helper()
	r := &memoryRepo{s: domain.State{Version: 1}}
	e := &fakeExecutor{}
	u := New(r, e)
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	u.now = func() time.Time { return now }
	j, err := u.Add(context.Background(), domain.Job{Title: "Review", Prompt: "Review CI", WorkspaceID: "workspace", WorkflowID: "workflow", Sandbox: "read-only", IntervalMinutes: interval})
	if err != nil {
		t.Fatal(err)
	}
	return u, r, e, &now, j.ID
}
func tick(t *testing.T, u *Usecase) {
	t.Helper()
	if err := u.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
}
func TestRecurringDoesNotOverlapAndMissedIntervalsCoalesce(t *testing.T) {
	u, r, e, now, _ := fixture(t, 60)
	tick(t, u)
	*now = now.Add(24 * time.Hour)
	tick(t, u)
	if e.prepared != 1 {
		t.Fatal("overlapped active task")
	}
	e.status = "paused"
	tick(t, u)
	if e.prepared != 1 {
		t.Fatal("repeated while waiting for human")
	}
	e.status = "completed"
	tick(t, u)
	tick(t, u)
	if e.prepared != 2 || len(r.s.Jobs[0].History) != 2 {
		t.Fatalf("catch up should dispatch once: %+v", r.s)
	}
}
func TestOneShotAndPause(t *testing.T) {
	u, _, e, now, _ := fixture(t, 0)
	_ = u.Pause(context.Background(), true)
	tick(t, u)
	if e.prepared != 0 {
		t.Fatal("paused dispatched")
	}
	_ = u.Pause(context.Background(), false)
	tick(t, u)
	e.status = "completed"
	*now = now.Add(365 * 24 * time.Hour)
	tick(t, u)
	if e.prepared != 1 {
		t.Fatal("one shot repeated")
	}
}
func TestDispatchErrorDoesNotCreateAnotherTask(t *testing.T) {
	u, r, e, _, _ := fixture(t, 5)
	e.dispatchErr = errors.New("permission denied")
	tick(t, u)
	tick(t, u)
	if e.prepared != 1 || r.s.Jobs[0].Status != "attention" || r.s.Jobs[0].TaskID == "" {
		t.Fatalf("lost failed dispatch: %+v", r.s)
	}
}
func TestInterruptedDispatchNeverRetriesBlindly(t *testing.T) {
	u, r, e, _, _ := fixture(t, 5)
	r.s.Jobs[0].Status = "dispatching"
	tick(t, u)
	tick(t, u)
	if e.prepared != 0 || r.s.Jobs[0].Status != "attention" {
		t.Fatal("interrupted reservation dispatched")
	}
}
func TestReservationMustPersistBeforeSideEffects(t *testing.T) {
	u, r, e, _, _ := fixture(t, 5)
	r.fail = true
	if u.Tick(context.Background()) == nil {
		t.Fatal("expected disk error")
	}
	if e.prepared != 0 {
		t.Fatal("created before durable reservation")
	}
}
func TestConcurrentSchedulersClaimOnlyOnce(t *testing.T) {
	u, r, e, _, _ := fixture(t, 5)
	v := New(r, e)
	v.now = u.now
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := v.Tick(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if e.prepared != 1 {
		t.Fatalf("created %d copies", e.prepared)
	}
}
func TestWaitChecksBackOffWithoutStartingModels(t *testing.T) {
	u, r, e, now, _ := fixture(t, 5)
	tick(t, u)
	e.status = "waiting"
	tick(t, u)
	tick(t, u)
	if e.polled != 1 || e.prepared != 1 {
		t.Fatal("polled without backoff")
	}
	*now = now.Add(5 * time.Minute)
	tick(t, u)
	if e.polled != 2 || r.s.Jobs[0].NextCheck.Sub(*now) != 10*time.Minute {
		t.Fatal("missing exponential backoff")
	}
	_ = u.Pause(context.Background(), true)
	*now = now.Add(time.Hour)
	tick(t, u)
	if e.polled != 2 {
		t.Fatal("paused scheduler polled")
	}
	_ = u.Pause(context.Background(), false)
	e.ready = true
	tick(t, u)
	if r.s.Jobs[0].Status != "running" || e.prepared != 1 {
		t.Fatal("did not resume same task")
	}
}
func TestRunAndDeleteRejectActiveTask(t *testing.T) {
	u, _, _, _, id := fixture(t, 0)
	tick(t, u)
	for _, action := range []string{"run", "delete"} {
		if u.Action(context.Background(), id, action) == nil {
			t.Fatalf("accepted %s while active", action)
		}
	}
}

func TestManualDispatchRechecksResumedWorkbenchTask(t *testing.T) {
	u, _, e, _, id := fixture(t, 0)
	tick(t, u)
	e.status = "completed"
	tick(t, u)
	e.status = "running" // resumed outside team mode after its last snapshot
	if u.Action(context.Background(), id, "run") == nil {
		t.Fatal("stale completion allowed duplicate dispatch")
	}
	if u.Action(context.Background(), id, "delete") == nil {
		t.Fatal("stale completion removed active goal")
	}
}

func TestRepeatedCompletedCIWaitsHaveWakeLimit(t *testing.T) {
	u, r, e, now, id := fixture(t, 0)
	tick(t, u)
	e.ready = true
	for range domain.MaxAutomaticWakes {
		e.status = "waiting"
		*now = now.Add(time.Hour)
		tick(t, u)
	}
	e.status = "waiting"
	*now = now.Add(time.Hour)
	tick(t, u)
	if e.polled != domain.MaxAutomaticWakes || r.s.Jobs[0].Error == "" {
		t.Fatal("runaway CI wake loop")
	}
	if err := u.Action(context.Background(), id, "enable"); err != nil {
		t.Fatal(err)
	}
	tick(t, u)
	if e.polled != domain.MaxAutomaticWakes+1 {
		t.Fatal("explicit re-enable did not reset wake budget")
	}
}

func TestRoutineCadenceDuringExecution(t *testing.T) {
	ctx := context.Background()
	u, r, e, now, id := fixture(t, 1440)
	tick(t, u)
	before := r.s.Jobs[0]
	if err := u.SetRoutineCadence(ctx, id, 15, ""); err != nil {
		t.Fatal(err)
	}
	got := r.s.Jobs[0]
	if got.TaskID != before.TaskID || got.Status != before.Status || !got.NextRun.Equal(before.DispatchedAt.Add(15*time.Minute)) {
		t.Fatalf("reschedule lost current execution: %+v", got)
	}
	*now = now.Add(time.Hour)
	tick(t, u)
	if e.prepared != 1 {
		t.Fatal("overlap")
	}
	if err := u.Action(ctx, id, "disable"); err != nil {
		t.Fatal(err)
	}
	e.status = "completed"
	tick(t, u)
	if e.prepared != 1 {
		t.Fatal("disabled timer dispatched")
	}
	if err := u.Action(ctx, id, "enable"); err != nil {
		t.Fatal(err)
	}
	tick(t, u)
	tick(t, u)
	if e.prepared != 2 {
		t.Fatal("expected exactly one catch-up")
	}
}

func TestRoutineCalendarAndManualRun(t *testing.T) {
	ctx := context.Background()
	u, r, e, now, id := fixture(t, 1440)
	*now = time.Date(2026, 11, 20, 10, 0, 0, 0, time.Local)
	if err := u.SetRoutineCadence(ctx, id, 1440, domain.WeekdayMorning); err != nil {
		t.Fatal(err)
	}
	monday := time.Date(2026, 11, 23, 9, 0, 0, 0, time.Local)
	if !r.s.Jobs[0].NextRun.Equal(monday) {
		t.Fatalf("next %v", r.s.Jobs[0].NextRun)
	}
	tick(t, u)
	if e.prepared != 0 {
		t.Fatal("ran before due")
	}
	if err := u.Action(ctx, id, "run"); err != nil {
		t.Fatal(err)
	}
	tick(t, u)
	if e.prepared != 1 || !r.s.Jobs[0].NextRun.Equal(monday) {
		t.Fatal("manual run shifted calendar")
	}
	e.status = "completed"
	*now = monday
	tick(t, u)
	tick(t, u)
	if e.prepared != 2 || !r.s.Jobs[0].NextRun.Equal(monday.AddDate(0, 0, 1)) {
		t.Fatal("weekday dispatch")
	}
	if err := u.SetRoutineCadence(ctx, id, 10080, domain.MondayMorning); err != nil {
		t.Fatal(err)
	}
	if !r.s.Jobs[0].NextRun.Equal(monday.AddDate(0, 0, 7)) {
		t.Fatal("weekly should skip current slot")
	}
	if u.SetRoutineCadence(ctx, id, 0, "") == nil || u.SetRoutineCadence(ctx, id, 60, domain.MondayMorning) == nil {
		t.Fatal("invalid cadence accepted")
	}
}

func TestTeamCancelPreservesFutureSchedule(t *testing.T) {
	u, r, e, now, id := fixture(t, 60)
	tick(t, u)
	*now = now.Add(2 * time.Hour)
	r.s.AutoRepair = true
	r.s.Decisions = []domain.Decision{{TaskID: r.s.Jobs[0].TaskID}, {TaskID: "other"}}
	if err := u.Action(t.Context(), id, "cancel"); err != nil {
		t.Fatal(err)
	}
	tick(t, u)
	if j := r.s.Jobs[0]; j.Status != "cancelled" || !j.Enabled || e.prepared != 1 || !r.s.Decisions[0].Closed || r.s.Decisions[1].Closed {
		t.Fatalf("incorrect cancellation: %+v", j)
	}
	*now = now.Add(time.Hour)
	tick(t, u)
	if e.prepared != 2 {
		t.Fatal("next scheduled dispatch was lost")
	}
}
