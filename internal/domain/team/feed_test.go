package team

import "testing"

func TestFeedSenderMatchesRecordedAssignment(t *testing.T) {
	job := Job{ID: "child", TaskID: "ts_child", Source: "delegate"}
	state := State{Members: DefaultMembers(), Jobs: []Job{job}}
	item := FeedItem{Kind: "result", From: "团队", JobID: job.ID, TaskID: job.TaskID, Brief: &BriefTag{Agent: "lead"}}
	if got := state.FeedSender(item); got != UnassignedMember || got != job.MemberName(state.Members) {
		t.Fatalf("unassigned job mislabeled as %s", got)
	}
	state.Jobs[0].MemberID = "engineer"
	if got := state.FeedSender(item); got != "工程师" {
		t.Fatal(got)
	}
	state.Jobs[0].TaskID = "ts_new"
	if got := state.FeedSender(item); got != UnassignedMember {
		t.Fatal("new run changed old sender", got)
	}
	item.From = "审查员"
	if got := state.FeedSender(item); got != "审查员" {
		t.Fatal("lost recorded sender", got)
	}
	if got := state.FeedSender(FeedItem{Kind: "brain", From: "团队助手"}); got != "团队助手" {
		t.Fatal(got)
	}
}
