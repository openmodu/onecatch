package desktop

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamengine"
	"github.com/openmodu/onecatch/internal/service/teamlog"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/testutil/teamtest"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestHubDelayedReadyPreservesStop(t *testing.T) {
	e := teamengine.New(t.TempDir())
	if err := localfile.WriteTextAtomic(filepath.Join(e.Home, "connection.json"), "{}"); err != nil {
		t.Fatal(err)
	}
	var first, restarted engineProcess
	for _, step := range []struct {
		proc     *engineProcess
		on, want bool
	}{
		{&first, false, false},
		{&first, true, false}, // Late success from the old startup probe.
		{&restarted, true, true},
		{&first, true, true},
	} {
		if err := step.proc.setAutoStart(e, step.on); err != nil || e.AutoStart() != step.want {
			t.Fatalf("auto-start after %v = %v, want %v: %v", step.on, e.AutoStart(), step.want, err)
		}
	}
}

// Opt-in offline test. Read only a local, pinned archive, give the child
// no model CLIs, cloud credentials, history, or scheduled model work.
func TestHubLocalServerIntegration(t *testing.T) {
	source := os.Getenv("ONECATCH_TEST_TEAM_SOURCE")
	if source == "" {
		t.Skip("set ONECATCH_TEST_TEAM_SOURCE to a local Team Hub git checkout")
	}
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("Bun not installed")
	}
	a, _ := newStorageTestApp(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	t.Setenv("HOME", t.TempDir())
	// Test the actual startup path. Test mode in older packages skipped the download.
	t.Setenv("NODE_ENV", "production")
	engine := teamengine.New(a.DataRoot())
	if err = engine.Setup(ctx, source, port); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err = os.Symlink(bun, filepath.Join(bin, "bun")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "HUB_") || strings.HasSuffix(key, "_API_KEY") || strings.HasSuffix(key, "_TOKEN") {
			t.Setenv(key, "")
		}
	}
	a.StartConfiguredTeamEngine()
	defer a.StopTeamEngine(ctx)
	for {
		s, err := a.TeamSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if s.Connected {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("autostart: %s", s.EngineError)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !a.TeamEngineRunning() {
		t.Fatal("configured service was not started")
	}
	c, err := engine.Connection()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{
		"/": 404, "/index.html": 404, "/manifest.webmanifest": 404, "/sw.js": 404,
		"/api/status": 401, "/media/test.png": 401,
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL()+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want || strings.Contains(resp.Header.Get("Content-Type"), "html") {
			t.Fatalf("unexpected response to %s: %s %s", path, resp.Status, resp.Header.Get("Content-Type"))
		}
	}
	if _, err = c.View(ctx, "prs"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "proof.png")
	if err = os.WriteFile(p, []byte("\x89PNG\r\n\x1a\nfixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = a.TeamChat(ctx, domain.BrainRequest{Text: "D-0001 A", Images: []string{p}}); err != nil {
		t.Fatal(err)
	}
	s, err := a.TeamSnapshot(ctx)
	if err != nil || len(s.Jobs) > 0 || len(s.Feed) < 1 || !strings.Contains(s.Feed[0].Text, "D-0001 A") || len(s.Feed[0].Attachments) != 1 {
		t.Fatalf("projection %v %+v", err, s.Feed)
	}
	data, err := a.TeamMedia(ctx, s.Feed[0].Attachments[0])
	if err != nil || string(data) != "\x89PNG\r\n\x1a\nfixture" {
		t.Fatalf("media %v %q", err, data)
	}
	testHubPairedClient(t, ctx, a, s.Feed[0].Attachments[0], data)
	// Only the isolated test server's key store is used here.
	key := domain.ConsoleRequest{Op: "key.put", ID: "FIXTURE_TEST", Value: "fake"}
	if _, err := a.TeamConsole(ctx, key); err != nil {
		t.Fatal(err)
	}
	keys, err := a.TeamConsole(ctx, domain.ConsoleRequest{Op: "keys"})
	if err != nil || len(keys.Keys) != 1 || keys.Keys[0].Name != key.ID || keys.Keys[0].Updated == "" {
		t.Fatalf("missing key metadata: %v", err)
	}
	if _, err := a.TeamConsole(ctx, key); err == nil {
		t.Fatal("overwrote a key without observing its version")
	}
	key.Previous, key.Value = keys.Keys[0].Updated, ""
	if _, err := a.TeamConsole(ctx, key); err == nil {
		t.Fatal("empty replacement would delete a key")
	}
	key.Op = "key.remove"
	if _, err := a.TeamConsole(ctx, key); err != nil {
		t.Fatal(err)
	}
	// Inject an owner-held decision into this test server's isolated store.
	// The upstream service still reads it, serves it and handles the answer.
	card := "---\nid: D-0002\nquestion: proceed?\nheld: " + time.Now().UTC().Format(time.RFC3339) + "\noptions: A: yes | B: no\n---\n"
	if err = os.WriteFile(filepath.Join(engine.Home, "data", "decisions", "open", "D-0002.md"), []byte(card), 0600); err != nil {
		t.Fatal(err)
	}
	event := `{"id":"prompt","ts":"2026-01-01T12:00:00Z","ref":"D-0002","kind":"decision","text":"proceed?","options":["A: yes","B: no"]}`
	if err = os.WriteFile(filepath.Join(engine.Home, "feed", "card.jsonl"), []byte(event+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err = a.TeamSnapshot(ctx)
	if err != nil || len(s.Decisions) != 1 || s.Decisions[0].ID != "hub-D-0002" {
		t.Fatalf("open decision %+v %v", s.Decisions, err)
	}
	id := s.Decisions[0].ID
	if err = a.AnswerTeamDecisionWithOptions(ctx, id, "A", true); err == nil {
		t.Fatal("upstream decision accepted a local unlock")
	}
	if err = a.AnswerTeamDecision(ctx, id, "B"); err != nil {
		t.Fatal(err)
	}
	if err = a.AnswerTeamDecision(ctx, id, "A"); err == nil {
		t.Fatal("already answered upstream card accepted")
	}
	s, err = a.TeamSnapshot(ctx)
	if err != nil || len(s.Decisions) != 0 {
		t.Fatalf("answered card still active %+v %v", s.Decisions, err)
	}
	// Keep the worker idle while exercising real upstream task creation,
	// ticket reads, follow-ups, and cancellation through the production service.
	if err = a.PauseTeam(ctx, true); err != nil {
		t.Fatal(err)
	}
	j, err := a.CreateTeamGoal(ctx, domain.Job{Title: "--literal flag", Prompt: "offline-only fixture"})
	if err != nil || !domain.IsHubTask(j.ID) {
		t.Fatalf("add %+v %v", j, err)
	}
	s, err = a.TeamSnapshot(ctx)
	if err != nil || !s.Connected || !s.Paused || len(s.Jobs) == 0 || s.Jobs[0].ID != j.ID || s.Jobs[0].Title != "--literal flag" {
		t.Fatalf("hub %+v %v", s, err)
	}
	task, records, offset, err := a.TeamSession(j.ID, 0)
	if err != nil || task.ID != j.ID || len(records) == 0 || !records[0].Owner {
		t.Fatalf("task %+v %v", task, err)
	}
	if err = a.SubmitTeamMessageWithAttachments(ctx, j.ID, "offline follow up", []string{p}); err != nil {
		t.Fatal(err)
	}
	_, more, _, err := a.TeamSession(j.ID, offset)
	if err != nil || len(more) == 0 || !more[0].Owner || more[0].Event.Text != "offline follow up" || len(more[0].Event.Attachments) != 1 {
		t.Fatalf("reply %+v %v", more, err)
	}
	if err = a.CancelTeamJob(ctx, j.ID, j.ID, nil); err != nil {
		t.Fatal(err)
	}
	task, _, _, err = a.TeamSession(j.ID, 0)
	if err != nil || task.Status != "cancelled" {
		t.Fatalf("cancel %+v %v", task, err)
	}
	finished, err := a.CreateTeamGoal(ctx, domain.Job{Title: "finish without running", Prompt: "offline fixture"})
	if err != nil {
		t.Fatal(err)
	}
	stale := 42
	if err := a.CloseTeamJob(ctx, finished.ID, finished.ID, &stale, true); err == nil {
		t.Fatal("accepted old attempt")
	}
	if err := (&hostedTeam{a}).JobAction(ctx, finished.ID, worker.TeamJobActionInput{Action: "done", TaskID: finished.ID}); err != nil {
		t.Fatal(err)
	}
	after, _, _, err := a.TeamSession(finished.ID, 0)
	if err != nil || after.Status != "completed" {
		t.Fatalf("manual completion: %q %v", after.Status, err)
	}
	if err = a.PauseTeam(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.DataRoot(), "team.json")); !os.IsNotExist(err) {
		t.Fatal("Team Hub created a legacy team store")
	}
	if err = a.StopTeamEngine(ctx); err != nil || a.TeamEngineRunning() {
		t.Fatalf("shutdown %v", err)
	}
	if engine.AutoStart() {
		t.Fatal("manual stop must survive restart")
	}
	if _, err = a.TeamChat(ctx, domain.BrainRequest{Text: "never enqueue"}); err == nil {
		t.Fatal("silent local fallback after shutdown")
	}
}

func TestHubNoLocalFallbackOrReplay(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := t.Context()
	path := filepath.Join(a.DataRoot(), "team.json")
	original := domain.State{Version: 1, Jobs: []domain.Job{{ID: "old", TaskID: "ts_old", Enabled: true, Status: "queued", Title: "do not resume"}}, Decisions: []domain.Decision{{ID: "old"}}}
	if err := localfile.WriteJSONAtomic(path, original); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a.indexLegacyTeamTasks()
	a.StartConfiguredTeamEngine()
	s, err := a.TeamSnapshot(ctx)
	if err != nil || s.Engine != "hub" || s.Connected || len(s.Jobs) != 1 || s.Jobs[0].Enabled || s.Jobs[0].Status != "archived" || len(s.Decisions) > 0 {
		t.Fatalf("archive %+v %v", s, err)
	}
	if _, err = a.TeamChat(ctx, domain.BrainRequest{Text: "never enqueue"}); err == nil {
		t.Fatal("local chat accepted")
	}
	if _, err = a.CreateTeamGoal(ctx, domain.Job{Title: "never enqueue"}); err == nil {
		t.Fatal("local goal accepted")
	}
	if err = (&hostedTeam{app: a}).JobAction(ctx, "old", worker.TeamJobActionInput{Action: "run"}); err == nil {
		t.Fatal("old task resumed")
	}
	if err = a.AnswerTeamDecision(ctx, "old", "A"); err == nil {
		t.Fatal("local approval accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("legacy store mutated")
	}
	if _, err = os.Stat(filepath.Join(a.DataRoot(), "team", "pending")); !os.IsNotExist(err) {
		t.Fatal("created a local queue")
	}
}

func TestHubThreadRollingWindow(t *testing.T) {
	rec := func(ts int64) teamlog.Record { return teamlog.Record{Event: agentrun.Event{At: time.UnixMilli(ts)}} }
	rows, next := threadRecordsSince([]teamlog.Record{rec(1000), rec(2000), rec(2000)}, 0)
	if len(rows) != 3 {
		t.Fatal(rows)
	}
	rows, last := threadRecordsSince([]teamlog.Record{rec(2000), rec(2000), rec(2001)}, next)
	if len(rows) != 1 || last <= next {
		t.Fatal(rows)
	}
	if rows, _ := threadRecordsSince([]teamlog.Record{rec(2000), rec(2000), rec(2001)}, last); len(rows) != 0 {
		t.Fatal("duplicate records")
	}
}

func TestHubExternalHubSharedByMainAndTopics(t *testing.T) {
	a, _ := newStorageTestApp(t)
	messages := teamtest.Start(t, a.DataRoot())
	if err := a.StartTeamEngine(t.Context()); err != nil || a.TeamEngineRunning() {
		t.Fatalf("external hub ownership %v", err)
	}
	if err := a.StopTeamEngine(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"", "ci"} {
		if _, err := a.TeamChat(t.Context(), domain.BrainRequest{ChannelSlug: slug, ReplyTo: "T-0001", Text: "same hub"}); err != nil {
			t.Fatal(err)
		}
		select {
		case m := <-messages:
			if m.Channel != slug || m.Reply != "T-0001" || m.Text != "same hub" || m.Thread {
				t.Fatal(m)
			}
		default:
			t.Fatal("no send")
		}
	}
	if _, err := a.TeamChat(t.Context(), domain.BrainRequest{Text: "restricted", Sandbox: "read-only"}); err == nil {
		t.Fatal("silently dropped requested sandbox")
	}
	if err := a.SubmitTeamMessage(t.Context(), "ts_old", "no replay"); err == nil {
		t.Fatal("old followup accepted")
	}
	if len(messages) != 0 {
		t.Fatal("unexpected owner message")
	}
}

// Explicitly opt in to using a real model. The default integration test
// exercises the same service with provider executables removed from PATH.
func TestLiveTeamDebugFlow(t *testing.T) {
	if os.Getenv("ONECATCH_LIVE_TEAM_DEBUG") != "1" {
		t.Skip("set ONECATCH_LIVE_TEAM_DEBUG=1 for live Team Hub debugging")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	a, _ := newStorageTestApp(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if err = teamengine.New(a.DataRoot()).Setup(ctx, os.Getenv("ONECATCH_TEST_TEAM_SOURCE"), port); err != nil {
		t.Fatal(err)
	}
	if err = a.StartTeamEngine(ctx); err != nil {
		t.Fatal(err)
	}
	defer a.StopTeamEngine(ctx)
	j, err := a.CreateTeamGoal(ctx, domain.Job{Title: "验证团队通路", Prompt: "请用一句话确认你收到这条消息。不要读写文件或调用外部工具。"})
	if err != nil {
		t.Fatal(err)
	}
	for {
		s, _, _, err := a.TeamSession(j.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s %s", j.ID, s.Status)
		switch s.Status {
		case "completed":
			return
		case "failed", "cancelled":
			t.Fatalf("task stopped: %s", s.Summary)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(2 * time.Second):
		}
	}
}

func testHubPairedClient(t *testing.T, ctx context.Context, a *Service, ref string, want []byte) {
	t.Helper()
	server := worker.NewServer("mac", "Mac", "token", nil, remoteWritingEngine{}, 1)
	server.SetSharedTeam(&hostedTeam{a})
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), false)
	ts := httptest.NewTLSServer(server.Handler())
	defer ts.Close()
	defer server.CloseRunStreams()
	phone := worker.NewClient()
	paired, err := phone.Pair(ctx, ts.URL, "PAIR1234")
	if err != nil {
		t.Fatal(err)
	}
	cfg := worker.Config{BaseURL: ts.URL, Token: paired.Token, ServerCertificateSHA256: paired.ServerCertificateSHA256}
	changes := make(chan struct{}, 8)
	end := make(chan error, 1)
	watch, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		end <- phone.WatchTeam(watch, cfg, func() {
			select {
			case changes <- struct{}{}:
			default:
			}
		})
	}()
	wait := func() {
		t.Helper()
		select {
		case <-changes:
		case err := <-end:
			t.Fatalf("stream ended: %v", err)
		case <-time.After(4 * time.Second):
			t.Fatal("missing Team Hub v2 change")
		}
	}
	wait()
	const video = "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"
	if _, err := phone.TeamChat(ctx, cfg, worker.TeamChatInput{Text: "D-0001 B", Images: []worker.UploadedImage{{Name: "private.mp4", MIMEType: "video/mp4", Data: []byte(video)}}}); err != nil {
		t.Fatal(err)
	}
	wait()
	snap, err := phone.TeamSnapshot(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var recording string
	for _, item := range snap.State.Feed {
		if strings.Contains(item.Text, "D-0001 B") && len(item.Attachments) == 1 {
			recording = item.Attachments[0]
		}
	}
	if !strings.HasSuffix(recording, ".mp4") || strings.Contains(recording, "private") {
		t.Fatalf("unexpected recording ref %q", recording)
	}
	if data, err := phone.TeamMedia(ctx, cfg, recording); err != nil || string(data) != video {
		t.Fatalf("paired video %v %v", len(data), err)
	}
	out, err := phone.TeamMedia(ctx, cfg, ref)
	if err != nil || string(out) != string(want) {
		t.Fatalf("paired media %v", err)
	}
	if _, err := phone.TeamMedia(ctx, cfg, "/media/../api/settings"); err == nil {
		t.Fatal("invalid media path accepted")
	}
	call := func(q domain.ConsoleRequest) domain.ConsoleResult {
		t.Helper()
		out, err := phone.TeamConsole(ctx, cfg, q)
		if err != nil {
			t.Fatalf("paired console %q %q: %v", q.Op, q.Action, err)
		}
		return out
	}
	config := call(domain.ConsoleRequest{Op: "settings"}).Options
	if config == nil || len(config.Agents) == 0 || len(config.Routines) == 0 || !config.Judge {
		t.Fatalf("missing effective settings")
	}
	files := call(domain.ConsoleRequest{Op: "files", ID: "agents/"}).Files
	if len(files) == 0 {
		t.Fatal("no member profiles")
	}
	doc := call(domain.ConsoleRequest{Op: "file", ID: files[0].Path}).File
	if doc == nil || doc.Content == "" {
		t.Fatal("empty profile")
	}
	for _, q := range []domain.ConsoleRequest{
		{Op: "file", ID: "memory/../../connection.json"},
		{Op: "keys"}, {Op: "key.put", ID: "FIXTURE_TEST", Value: "fake"}, {Op: "secrets/reveal"}, {Op: "set", Action: "mcp.edit", Value: `{"name":"x","type":"stdio","command":"x"}`},
	} {
		if _, err := phone.TeamConsole(ctx, cfg, q); err == nil {
			t.Fatalf("unexpected access %s", q.Op)
		}
	}
	for _, q := range []domain.ConsoleRequest{
		{Op: "set", Action: "agent.clis", ID: "lead", Value: "dsh,pi"},
		{Op: "set", Action: "personal.clis", Previous: "auto", Value: "agy,trae"},
		{Op: "set", Action: "agent.autonomy", ID: "lead", Value: "assisted"},
		{Op: "set", Action: "routine.every", ID: config.Routines[0].Name, Value: "3h"},
		{Op: "set", Action: "notify", ID: "decision", Value: "false"},
		{Op: "set", Action: "quiet", Value: "22:00-08:00"},
		{Op: "set", Action: "media", Value: "14"},
	} {
		call(q)
	}
	updated := call(domain.ConsoleRequest{Op: "settings"}).Options
	if strings.Join(updated.Personal, ",") != "agy,trae" || strings.Join(updated.Assistant, ",") != "agy,trae" {
		t.Fatalf("paired device lost assistant preferences: %v %v", updated.Personal, updated.Assistant)
	}
	if _, err := phone.TeamConsole(ctx, cfg, domain.ConsoleRequest{Op: "set", Action: "personal.clis", Previous: "auto", Value: "grok"}); err == nil {
		t.Fatal("stale device silently changed the personal assistant")
	}
	snap, err = phone.TeamSnapshot(ctx, cfg)
	if err != nil || strings.Join(snap.State.Assistant, ",") != "agy,trae" {
		t.Fatalf("paired assistant snapshot: %v %v", snap.State.Assistant, err)
	}
	ok := false
	for _, a := range updated.Agents {
		if a.ID == "lead" {
			ok = !a.FollowsPersonal && strings.Join(a.CLIs, ",") == "dsh,pi" && a.Autonomy == "assisted"
		} else if !a.FollowsPersonal || strings.Join(a.CLIs, ",") != "agy,trae" {
			t.Fatalf("unconfigured member %s did not follow the assistant: %v", a.ID, a.CLIs)
		}
	}
	enabled, present := updated.Notifications.Kinds["decision"]
	if !ok || updated.MediaDays != 14 || updated.Routines[0].Every != "3h" || !present || enabled || updated.Notifications.Quiet == nil {
		t.Fatalf("upstream settings not persisted, agent=%v media=%d schedule=%s notify=%+v", ok, updated.MediaDays, updated.Routines[0].Every, updated.Notifications)
	}
	call(domain.ConsoleRequest{Op: "set", Action: "agent.clis", ID: "lead", Previous: "dsh,pi"})
	for _, member := range call(domain.ConsoleRequest{Op: "settings"}).Options.Agents {
		if !member.FollowsPersonal || strings.Join(member.CLIs, ",") != "agy,trae" {
			t.Fatalf("failed to clear override for %s", member.ID)
		}
	}
	// A phone command, console action and desktop snapshot see the same
	// task. Keep the host paused throughout so no real tool can launch.
	if err := a.PauseTeam(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err := phone.TeamChat(ctx, cfg, worker.TeamChatInput{Text: "/loop --max 3 核对数据 --until 来源完整"}); err != nil {
		t.Fatal(err)
	}
	snap, err = phone.TeamSnapshot(ctx, cfg)
	if err != nil || len(snap.State.Jobs) != 1 {
		t.Fatalf("paired loop: %v %+v", err, snap.State.Jobs)
	}
	job := snap.State.Jobs[0]
	if job.Loop == nil || job.Loop.Round != 0 || job.Loop.Max != 3 {
		t.Fatalf("missing loop state %+v", job)
	}
	call(domain.ConsoleRequest{Op: "loop", Action: "pause", ID: job.ID})
	local, err := a.TeamSnapshot(ctx)
	if err != nil || len(local.Jobs) != 1 || local.Jobs[0].Status != "paused" || local.Jobs[0].Loop == nil || !local.Jobs[0].Loop.Paused {
		t.Fatalf("desktop loop: %v %+v", err, local.Jobs)
	}
	if _, err := a.TeamConsole(ctx, domain.ConsoleRequest{Op: "loop", Action: "resume", ID: job.ID}); err != nil {
		t.Fatal(err)
	}
	call(domain.ConsoleRequest{Op: "loop", Action: "stop", ID: job.ID})
	snap, err = phone.TeamSnapshot(ctx, cfg)
	if err != nil || len(snap.State.Jobs) != 1 || snap.State.Jobs[0].Status != "cancelled" {
		t.Fatalf("paired stop: %v %+v", err, snap.State.Jobs)
	}
	stop()
	select {
	case <-end:
	case <-time.After(2 * time.Second):
		t.Fatal("team stream did not disconnect")
	}
}
