package workflows

import (
	"testing"
	"time"
)

func TestWaitOutcomePersistsConditionAndDoesNotCompleteNode(t *testing.T) {
	d := Normalize(Definition{ID: "ci", Name: "CI", Steps: []Step{{ID: "work", Name: "Work", Runtime: "codex"}}})
	run, err := NewRun(d, "run", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run, err = Start(d, run, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run.Nodes["work"] = NodeState{StepID: "work", Status: NodeRunning}
	o, err := ParseOutcome(`{"verdict":"wait","summary":"CI pending","wait":{"kind":"github-actions","url":"https://github.com/openmodu/onecatch/actions/runs/123"}}`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ApplyOutcome(d, run, "work", o, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != RunPaused || got.PauseReason != "waiting" || got.Nodes["work"].Wait.URL != o.Wait.URL || got.Nodes["work"].Status == NodeCompleted {
		t.Fatalf("wait lost: %+v", got)
	}
	if run.Nodes["work"].Wait != nil {
		t.Fatal("mutated input")
	}
}
func TestWaitRejectsCommandsAndUntrustedURLs(t *testing.T) {
	for _, url := range []string{"https://evil.com/a/b/actions/runs/1", "https://github.com/a/b/actions/runs/1;rm -rf /", "http://github.com/a/b/actions/runs/1", "https://github.com/a/b/actions/runs/1?x=1", ""} {
		if ValidateWait(&WaitCondition{Kind: "github-actions", URL: url}) == nil {
			t.Fatalf("accepted %q", url)
		}
	}
	if _, err := ParseOutcome(`{"verdict":"wait","summary":"wait","wait":{"kind":"shell","url":"echo ok"}}`); err == nil {
		t.Fatal("accepted arbitrary wait check")
	}
}

func TestDelegateOutcomePausesAndCloneOwnsReports(t *testing.T) {
	d := Normalize(Definition{ID: "team_goal", Name: "Team", Steps: []Step{{ID: "work", Name: "Work", Runtime: "codex"}}})
	run, err := NewRun(d, "run", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run, err = Start(d, run, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run.Nodes["work"] = NodeState{StepID: "work", Status: NodeRunning}
	o, err := ParseOutcome(`{"verdict":"delegate","summary":"split work","team":{"followups":[{"title":"test","prompt":"test it"}],"lessons":["lesson"],"options":["A"]}}`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ApplyOutcome(d, run, "work", o, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != RunPaused || got.PauseReason != "delegated" {
		t.Fatal("delegation completed parent")
	}
	clone := CloneRun(got)
	clone.Nodes["work"].Team.FollowUps[0].Title = "changed"
	clone.Nodes["work"].Team.Lessons[0] = "changed"
	if got.Nodes["work"].Team.FollowUps[0].Title != "test" || got.Nodes["work"].Team.Lessons[0] != "lesson" {
		t.Fatal("clone aliases report")
	}
	if _, err := ParseOutcome(`{"verdict":"delegate","summary":"empty"}`); err == nil {
		t.Fatal("empty delegation accepted")
	}
}
func TestExternalTeamWaitEndpoints(t *testing.T) {
	for _, row := range []struct{ kind, url, endpoint string }{
		{"github-pull", "https://github.com/acme/app/pull/23", "repos/acme/app/pulls/23"},
		{"github-deployment", "https://api.github.com/repos/acme/app/deployments/81", "repos/acme/app/deployments/81/statuses"},
		{"github-pull", "https://github.com/../app/pull/23", ""},
		{"github-deployment", "https://api.github.com/repos/acme/app/deployments/8?other", ""},
	} {
		got, err := GitHubRunEndpoint(&WaitCondition{Kind: row.kind, URL: row.url})
		if got != row.endpoint || (err != nil) != (row.endpoint == "") {
			t.Errorf("%s: %s, %v", row.url, got, err)
		}
	}
}
